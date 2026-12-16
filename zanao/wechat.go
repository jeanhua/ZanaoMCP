package zanao

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// 微信授权登录（逆向自 c.zanao.com 网页端 /wxlogin）：
//  1. GET https://c.zanao.com/sc-api/user/qq/mploginurl?isIOS=false 获取 code 与登录链接（weixin://dl/business/?t=...）
//  2. 用户在微信中打开链接并授权（小程序页面 pages/openlogin/openlogin 会调用 /user/wxlogin 完成授权）
//  3. 轮询 GET https://c.zanao.com/sc-api/user/qq/logincheck?code=<code>&isIOS=false，status: 1=等待 2=成功 3=过期
//  4. 成功后从响应 data.user_token 或 cookie user_token 中取出 token。
//
// 实测部分情况下小程序端已经显示“登录成功”（/user/wxlogin 已返回 user_token），
// 但网页端 /user/qq/logincheck 仍长期返回 status=1。因此在 Windows 上额外支持
// 从本地 WeChatAppEx.exe（微信小程序运行时）内存中的登录响应提取 user_token，
// 作为等待状态下的兜底方案；非 Windows 平台自动退化为仅轮询 logincheck。
const (
	webLoginBase = "https://c.zanao.com/sc-api"
)

var webLoginUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"

// WeChatLoginSession 表示一次微信授权登录会话。
type WeChatLoginSession struct {
	Code     string
	URL      string
	alias    string
	client   *http.Client
	baseline map[string]bool
}

type wxEnvelope struct {
	ErrNo  int             `json:"errno"`
	ErrMsg string          `json:"errmsg"`
	Data   json.RawMessage `json:"data"`
}

func newWebLoginClient() (*http.Client, *cookiejar.Jar, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, nil, err
	}
	return &http.Client{Timeout: 20 * time.Second, Jar: jar}, jar, nil
}

func webLoginHeaders(alias string) map[string]string {
	return map[string]string{
		"X-Requested-With": "XMLHttpRequest",
		"X-Sc-Alias":       alias,
		"X-Sc-Platform":    "android",
		"Accept":           "application/json, text/plain, */*",
		"Accept-Language":  "zh-CN,zh;q=0.9",
		"Referer":          "https://c.zanao.com/wxlogin",
		"User-Agent":       webLoginUserAgent,
	}
}

func webRequest(client *http.Client, method, rawURL, alias string, form url.Values) ([]byte, error) {
	if method == http.MethodGet && len(form) > 0 {
		sep := "?"
		if strings.Contains(rawURL, "?") {
			sep = "&"
		}
		rawURL += sep + form.Encode()
	}
	var bodyReader io.Reader
	if method == http.MethodPost {
		bodyReader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, rawURL, bodyReader)
	if err != nil {
		return nil, err
	}
	for k, v := range webLoginHeaders(alias) {
		req.Header.Set(k, v)
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("微信登录接口 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

// StartWeChatLogin 调用网页端接口生成微信授权登录链接。
func StartWeChatLogin(alias string) (*WeChatLoginSession, error) {
	alias = strings.TrimSpace(alias)
	client, _, err := newWebLoginClient()
	if err != nil {
		return nil, err
	}
	body, err := webRequest(client, http.MethodGet, webLoginBase+"/user/qq/mploginurl", alias, url.Values{"isIOS": {"false"}})
	if err != nil {
		return nil, err
	}
	var env wxEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("解析微信登录链接响应失败: %w (body: %s)", err, string(body))
	}
	if env.ErrNo != 0 {
		return nil, &APIError{ErrNo: env.ErrNo, ErrMsg: env.ErrMsg}
	}
	var data struct {
		Code string `json:"code"`
		URL  string `json:"url"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return nil, fmt.Errorf("解析微信登录链接数据失败: %w", err)
	}
	if data.Code == "" || data.URL == "" {
		return nil, fmt.Errorf("微信登录接口未返回 code/url: %s", string(body))
	}
	sess := &WeChatLoginSession{
		Code:     data.Code,
		URL:      data.URL,
		alias:    alias,
		client:   client,
		baseline: map[string]bool{},
	}
	// 记录会话开始前微信小程序进程里已存在的 token，避免误把旧 token 当成本次登录结果。
	for _, tok := range scanWeChatTokens() {
		sess.baseline[tok.Token] = true
	}
	return sess, nil
}

// Check 查询一次微信授权状态。返回 status（1 等待，2 成功，3 过期）。
// 当 status==2 时同时返回 token（优先取响应 data.user_token，其次取 cookie user_token）；
// 在 Windows 上若网页 logincheck 仍为等待状态，会尝试从本地微信小程序登录响应中提取新的 token。
func (s *WeChatLoginSession) Check() (status int, token, alias string, err error) {
	body, reqErr := webRequest(s.client, http.MethodGet, webLoginBase+"/user/qq/logincheck", s.alias, url.Values{
		"code":  {s.Code},
		"isIOS": {"false"},
	})
	if reqErr == nil {
		var env wxEnvelope
		if e := json.Unmarshal(body, &env); e != nil {
			reqErr = fmt.Errorf("解析微信登录状态响应失败: %w (body: %s)", e, string(body))
		} else if env.ErrNo != 0 {
			reqErr = &APIError{ErrNo: env.ErrNo, ErrMsg: env.ErrMsg}
		} else {
			var data struct {
				Status    int    `json:"status"`
				UserToken string `json:"user_token"`
				Token     string `json:"token"`
			}
			if len(env.Data) > 0 && env.Data[0] == '{' {
				if e := json.Unmarshal(env.Data, &data); e != nil {
					reqErr = fmt.Errorf("解析微信登录状态数据失败: %w", e)
				}
			}
			if reqErr == nil {
				status = data.Status
				if status == 2 {
					token = data.UserToken
					if token == "" {
						token = data.Token
					}
					if token == "" && s.client != nil && s.client.Jar != nil {
						if u, e := url.Parse(webLoginBase); e == nil {
							for _, c := range s.client.Jar.Cookies(u) {
								if c.Name == "user_token" && c.Value != "" {
									token = c.Value
									break
								}
							}
						}
					}
					if token != "" {
						return 2, token, "", nil
					}
				}
			}
		}
	}

	// 兜底：从本地微信小程序（WeChatAppEx.exe）内存中的 /user/wxlogin 响应提取本次登录的新 token。
	for _, cand := range scanWeChatTokens() {
		if cand.Token == "" || s.baseline[cand.Token] {
			continue
		}
		alias = cand.Alias
		if alias == "" {
			alias = s.alias
		}
		if alias == "" {
			continue
		}
		if _, verr := NewZanaoClient(cand.Token, alias).GetUserInfo(); verr != nil {
			continue
		}
		s.baseline[cand.Token] = true
		return 2, cand.Token, alias, nil
	}

	if reqErr != nil {
		return 0, "", "", reqErr
	}
	return status, "", "", nil
}

// WeChatLoginAndSave 将微信登录得到的 token 与学校别名保存到本地配置。
func WeChatLoginAndSave(token, schoolAlias string) (Auth, error) {
	token = strings.TrimSpace(token)
	schoolAlias = strings.TrimSpace(schoolAlias)
	if token == "" {
		return Auth{}, fmt.Errorf("微信登录成功但未获取到 token")
	}
	a := Auth{
		Token:       token,
		SchoolAlias: schoolAlias,
		UpdatedAt:   time.Now(),
	}
	if err := SaveConfig(a); err != nil {
		return a, err
	}
	return a, nil
}
