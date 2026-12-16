package zanao

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"
)

type ZanaoClient struct {
	client      *resty.Client
	mu          sync.RWMutex
	refreshMu   sync.Mutex
	schoolalias string
	token       string
	initErr     error
}

func NewZanaoClient(token string, schoolAlias string) *ZanaoClient {
	return &ZanaoClient{
		client:      resty.New().SetTimeout(30 * time.Second),
		token:       token,
		schoolalias: schoolAlias,
	}
}

// NewErrorClient 返回一个所有请求都会直接返回指定错误的客户端（用于鉴权失败等场景）。
func NewErrorClient(err error) *ZanaoClient {
	c := NewZanaoClient("", "")
	c.initErr = err
	return c
}

func (c *ZanaoClient) currentToken() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.token
}

// postOnce 发送一次请求（不检查业务 errno）。
func (c *ZanaoClient) postOnce(target string, form map[string]string) ([]byte, error) {
	c.mu.RLock()
	token, alias := c.token, c.schoolalias
	c.mu.RUnlock()

	req := c.client.R().
		SetHeaders(getHeaders(token, alias))
	if len(form) > 0 {
		req = req.SetFormData(form)
	}
	resp, err := req.Post(target)
	if err != nil {
		return nil, err
	}
	return resp.Body(), nil
}

func envelopeError(body []byte) *APIError {
	var env struct {
		ErrNo  int    `json:"errno"`
		ErrMsg string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil
	}
	if env.ErrNo == 0 {
		return nil
	}
	return &APIError{ErrNo: env.ErrNo, ErrMsg: env.ErrMsg}
}

// postRaw 发送请求并检查业务 errno；遇到 errno=20（登录失效）时自动刷新 token 并重试一次。
func (c *ZanaoClient) postRaw(target string, form map[string]string) ([]byte, error) {
	if c.initErr != nil {
		return nil, c.initErr
	}
	usedToken := c.currentToken()
	body, err := c.postOnce(target, form)
	if err != nil {
		return nil, err
	}
	if ae := envelopeError(body); ae != nil {
		if ae.ErrNo == 20 && c.tryRefresh(usedToken) {
			body, err = c.postOnce(target, form)
			if err != nil {
				return nil, err
			}
			if ae2 := envelopeError(body); ae2 != nil {
				return nil, ae2
			}
			return body, nil
		}
		return nil, ae
	}
	return body, nil
}

// tryRefresh 在登录失效时尝试自动续期：
//  1. 调用 App 端 /app/checkuser 用 refresh_token 换取新 token；
//  2. 若环境变量提供 ZANAO_USERNAME + ZANAO_PASSWORD，则自动重新登录。
//
// 成功更新客户端 token 时返回 true。
func (c *ZanaoClient) tryRefresh(failedToken string) bool {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	c.mu.RLock()
	curToken, alias := c.token, c.schoolalias
	c.mu.RUnlock()
	if curToken != failedToken {
		// 其他并发请求已经刷新过 token
		return true
	}

	if curToken != "" {
		if info, err := AppCheckUser(curToken, alias); err == nil {
			newToken := curToken
			newAlias := alias
			if info.RefreshToken != "" {
				newToken = info.RefreshToken
			}
			if newAlias == "" && info.CommunityInfo.AliasName != "" {
				newAlias = info.CommunityInfo.AliasName
			}
			if newToken != curToken || newAlias != alias {
				c.mu.Lock()
				c.token = newToken
				c.schoolalias = newAlias
				c.mu.Unlock()
				if newToken != curToken {
					persistRefreshedToken(curToken, newToken, newAlias, "")
				}
				return true
			}
		}
	}

	username := strings.TrimSpace(os.Getenv("ZANAO_USERNAME"))
	password := os.Getenv("ZANAO_PASSWORD")
	if username != "" && password != "" {
		if token, err := AppLogin(username, password); err == nil && token != "" {
			newAlias := alias
			if info, err := AppCheckUser(token, newAlias); err == nil {
				if newAlias == "" && info.CommunityInfo.AliasName != "" {
					newAlias = info.CommunityInfo.AliasName
				}
				if info.RefreshToken != "" {
					token = info.RefreshToken
				}
			}
			c.mu.Lock()
			c.token = token
			c.schoolalias = newAlias
			c.mu.Unlock()
			persistRefreshedToken(curToken, token, newAlias, username)
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------------------- //
// 										读请求										//
// ------------------------------------------------------------------------------- //

func (c *ZanaoClient) fetchPost(url string) (*[]Post, error) {
	body, err := c.postRaw(url, nil)
	if err != nil {
		return nil, err
	}

	// 先尝试 data 为对象 {"data": {"list": [...]}} 的格式
	var resp dataList[Post]
	if err := json.Unmarshal(body, &resp); err == nil && resp.Data.List != nil {
		return &resp.Data.List, nil
	}

	// 否则尝试 data 为直接数组 {"data": [...]} 的格式
	var arrResp dataArray[Post]
	if err := json.Unmarshal(body, &arrResp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w (body: %s)", err, string(body))
	}
	return &arrResp.Data, nil
}

// GetPost 获取帖子列表
// fromTime: 起始时间戳，用于分页获取，设置为0表示从最新开始获取
func (c *ZanaoClient) GetPost(fromTime string) (*[]Post, error) {
	url := fmt.Sprintf("https://api.x.zanao.com/thread/v2/list?from_time=%s&with_comment=false&with_reply=false", fromTime)
	return c.fetchPost(url)
}

// GetHot 获取热门帖子列表
func (c *ZanaoClient) GetHot() (*[]Post, error) {
	return c.fetchPost("https://api.x.zanao.com/thread/hot?count=10&type=3")
}

// Search 搜索帖子（当前分类）
// keyword: 搜索关键词
// page: 页码
func (c *ZanaoClient) Search(keyword string, page int) (*[]Post, error) {
	keyword = url.QueryEscape(keyword)
	return c.fetchPost(fmt.Sprintf("https://api.x.zanao.com/thread/v2/search?wd=%s&cur_page=%d&cate_id=10", keyword, page))
}

// SearchHistory 搜索历史帖子
// keyword: 搜索关键词
// page: 页码
// rangeTime: 时间范围，可选值为1d、3d、7d、1m、6m、1y
func (c *ZanaoClient) SearchHistory(keyword string, page int, rangeTime string) (*[]Post, error) {
	keyword = url.QueryEscape(keyword)
	return c.fetchPost(fmt.Sprintf("https://api.x.zanao.com/thread/v2/search?wd=%s&cur_page=%d&cate_id=20&range=%s", keyword, page, rangeTime))
}

// GetComment 获取帖子的评论列表
// threadID: 帖子ID
// sign: 签名参数
func (c *ZanaoClient) GetComment(threadID string) (*[]Comment, error) {
	url := fmt.Sprintf("https://api.x.zanao.com/comment/list?id=%s", threadID)
	body, err := c.postRaw(url, nil)
	if err != nil {
		return nil, err
	}
	var resp dataList[Comment]
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w (body: %s)", err, string(body))
	}
	return &resp.Data.List, nil
}

// GetMessage 获取用户消息列表
func (c *ZanaoClient) GetMessage() (*[]Message, error) {
	url := "https://api.x.zanao.com/msg/list?from_time=0"
	body, err := c.postRaw(url, nil)
	if err != nil {
		return nil, err
	}
	var resp dataList[Message]
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w (body: %s)", err, string(body))
	}
	return &resp.Data.List, nil
}

// GetUserInfo 获取当前用户信息
func (c *ZanaoClient) GetUserInfo() (*UserInfo, error) {
	url := "https://api.x.zanao.com/user/info?from=mine"
	body, err := c.postRaw(url, nil)
	if err != nil {
		return nil, err
	}
	var resp UserInfo
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w (body: %s)", err, string(body))
	}
	return &resp, nil
}

// GetCategory 获取帖子分类列表
func (c *ZanaoClient) GetCategory() (*[]Category, error) {
	url := "https://api.x.zanao.com/catelist?from=post&is_cross=0&cross_all=1"
	body, err := c.postRaw(url, nil)
	if err != nil {
		return nil, err
	}
	var resp cateList
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w (body: %s)", err, string(body))
	}
	return &resp.Data.CateList, nil
}

// GetThreadInfo 获取帖子详情
// threadID: 帖子ID
func (c *ZanaoClient) GetThreadInfo(threadID string) (*ThreadDetail, error) {
	url := "https://api.x.zanao.com/thread/info"
	body, err := c.postRaw(url, map[string]string{"id": threadID})
	if err != nil {
		return nil, err
	}
	var resp struct {
		ErrNo  int    `json:"errno"`
		ErrMsg string `json:"errmsg"`
		Data   struct {
			Detail ThreadDetail `json:"detail"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w (body: %s)", err, string(body))
	}
	if resp.ErrNo != 0 {
		return nil, &APIError{ErrNo: resp.ErrNo, ErrMsg: resp.ErrMsg}
	}
	return &resp.Data.Detail, nil
}

// ------------------------------------------------------------------------------- //
//
//	写请求										//
//
// ------------------------------------------------------------------------------- //

func postData[T any](c *ZanaoClient, url string) (*T, error) {
	body, err := c.postRaw(url, nil)
	if err != nil {
		return nil, err
	}
	var resp basicData[T]
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w (body: %s)", err, string(body))
	}
	return &resp.Data, nil
}

// LikePost 点赞帖子
// threadID: 帖子ID
func (c *ZanaoClient) LikePost(threadID string) (bool, error) {
	url := fmt.Sprintf("https://api.x.zanao.com/thread/like?id=%s&comment_id=0&action=1", threadID)
	if _, err := postData[any](c, url); err != nil {
		return false, err
	}
	return true, nil
}

// UnLikePost 取消点赞帖子
// threadID: 帖子ID
func (c *ZanaoClient) UnLikePost(threadID string) (bool, error) {
	url := fmt.Sprintf("https://api.x.zanao.com/thread/like?id=%s&comment_id=0&action=0", threadID)
	if _, err := postData[any](c, url); err != nil {
		return false, err
	}
	return true, nil
}

// LikeComment 点赞评论
// threadID: 帖子ID
// commentID: 评论ID
func (c *ZanaoClient) LikeComment(threadID string, commentID string) (bool, error) {
	url := fmt.Sprintf("https://api.x.zanao.com/comment/like?id=%s&comment_id=%s&action=1", threadID, commentID)
	if _, err := postData[any](c, url); err != nil {
		return false, err
	}
	return true, nil
}

// UnLikeComment 取消点赞评论
// threadID: 帖子ID
// commentID: 评论ID
func (c *ZanaoClient) UnLikeComment(threadID string, commentID string) (bool, error) {
	url := fmt.Sprintf("https://api.x.zanao.com/comment/like?id=%s&comment_id=%s&action=0", threadID, commentID)
	if _, err := postData[any](c, url); err != nil {
		return false, err
	}
	return true, nil
}

// PostComment 发表评论
// threadID: 帖子ID
// content: 评论内容
// replyCommentID: 回复的评论ID（可为空，设置为0）
// rootCommentID: 根评论ID（用于楼中楼回复，可空，设置为0）
// useAnon: 是否匿名（0:否, 1:是）
func (c *ZanaoClient) PostComment(threadID string, content string, replyCommentID string, rootCommentID string, useAnon int) (bool, error) {
	if replyCommentID == "" {
		replyCommentID = "0"
	}
	if rootCommentID == "" {
		rootCommentID = "0"
	}
	url := fmt.Sprintf("https://api.x.zanao.com/comment/post?id=%s&content=%s&reply_comment_id=%s&root_comment_id=%s&use_anon=%d&from=detail", threadID, url.QueryEscape(content), replyCommentID, rootCommentID, useAnon)
	if _, err := postData[any](c, url); err != nil {
		return false, err
	}
	return true, nil
}

// DeleteComment 删除评论
// threadID: 帖子ID
// commentID: 评论ID
func (c *ZanaoClient) DeleteComment(threadID string, commentID string) (bool, error) {
	url := fmt.Sprintf("https://api.x.zanao.com/comment/delete?comment_id=%s&id=%s", commentID, threadID)
	if _, err := postData[any](c, url); err != nil {
		return false, err
	}
	return true, nil
}

// CreatePost 创建新帖子
// title: 帖子标题
// content: 帖子内容
// cateID: 分类ID
// imgPaths: 图片路径（多个用逗号分隔）
// contactPerson: 联系人
// contactPhone: 联系电话
// contactQQ: 联系QQ
// contactWX: 联系微信
// isCommentClose: 是否关闭评论（0:否, 1:是）
func (c *ZanaoClient) CreatePost(title string, content string, cateID string, imgPaths string, contactPerson string, contactPhone string, contactQQ string, contactWX string, isCommentClose int) (bool, error) {
	url := fmt.Sprintf("https://api.x.zanao.com/thread/post?contact_person=%s&contact_phone=%s&contact_qq=%s&contact_wx=%s&title=%s&content=%s&img_paths=%s&cate_id=%s&certShow=10&is_comment_close=%d",
		url.QueryEscape(contactPerson),
		url.QueryEscape(contactPhone),
		url.QueryEscape(contactQQ),
		url.QueryEscape(contactWX),
		url.QueryEscape(title),
		url.QueryEscape(content),
		url.QueryEscape(imgPaths),
		cateID,
		isCommentClose,
	)
	if _, err := postData[any](c, url); err != nil {
		return false, err
	}
	return true, nil
}

// ChangePostStatus 修改帖子状态
// threadID: 帖子ID
// action: 操作类型 finish(结束帖子需求并隐藏发帖人信息)
func (c *ZanaoClient) ChangePostStatus(threadID string, action string) (bool, error) {
	url := fmt.Sprintf("https://api.x.zanao.com/thread/change?id=%s&act=%s", threadID, url.QueryEscape(action))
	if _, err := postData[any](c, url); err != nil {
		return false, err
	}
	return true, nil
}
