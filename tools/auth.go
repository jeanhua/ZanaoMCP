package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jeanhua/ZanaoMCP/zanao"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	wxLoginMu       sync.Mutex
	wxLoginSessions = map[string]*zanao.WeChatLoginSession{}
)

// LoginTool 登录赞哦账号工具（手机号/用户名 + 密码）
func LoginTool(s *mcp.Server) {
	s.AddTool(&mcp.Tool{
		Name:        "campus_market_login",
		Description: "使用手机号/用户名和密码登录赞哦账号，获取 token 并保存到本地配置（与 ZanaoCLI 共用）。登录后即可调用其他工具。如果没有密码，请使用 campus_market_wechat_login 进行微信授权登录。",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"username": map[string]interface{}{
					"type":        "string",
					"description": "手机号或用户名",
				},
				"password": map[string]interface{}{
					"type":        "string",
					"description": "登录密码",
				},
				"school_alias": map[string]interface{}{
					"type":        "string",
					"description": "学校别名（如 scu），不填则尝试从账号自动识别",
				},
			},
			"required": []string{"username", "password"},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			Username    string `json:"username"`
			Password    string `json:"password"`
			SchoolAlias string `json:"school_alias"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		if strings.TrimSpace(args.Username) == "" {
			return nil, fmt.Errorf("username 不能为空")
		}
		if args.Password == "" {
			return nil, fmt.Errorf("password 不能为空")
		}

		auth, err := zanao.LoginAndSave(args.Username, args.Password, args.SchoolAlias)
		if err != nil {
			return nil, err
		}

		var result strings.Builder
		result.WriteString("登录成功")
		if auth.Username != "" {
			result.WriteString("，账号: " + auth.Username)
		}
		if auth.SchoolAlias != "" {
			result.WriteString("，学校别名: " + auth.SchoolAlias)
		} else {
			result.WriteString("\n提示：未识别到学校别名，请再次调用并传入 school_alias（如 scu）")
			return &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: result.String()}},
			}, nil
		}

		if info, err := zanao.NewZanaoClient(auth.Token, auth.SchoolAlias).GetUserInfo(); err != nil {
			result.WriteString("\n警告：token 已保存，但校验失败: " + err.Error())
		} else {
			result.WriteString("\n登录校验通过：" + info.FriendlyText())
		}

		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: result.String()}},
		}, nil
	})
}

// AuthStatusTool 查看当前登录状态工具
func AuthStatusTool(s *mcp.Server) {
	s.AddTool(&mcp.Tool{
		Name:        "campus_market_auth_status",
		Description: "查看当前赞哦登录状态（token、学校别名、账号与校验结果）",
		InputSchema: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
			"required":   []string{""},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		auth := zanao.ResolveAuth()
		cfgPath, _ := zanao.ConfigPath()

		var result strings.Builder
		result.WriteString("配置文件: " + cfgPath + "\n")
		result.WriteString("Token: " + zanao.MaskToken(auth.Token) + "\n")
		result.WriteString("学校别名: " + auth.SchoolAlias + "\n")
		if auth.Username != "" {
			result.WriteString("账号: " + auth.Username + "\n")
		}
		if auth.Token == "" {
			result.WriteString("状态: 未登录")
		} else if auth.SchoolAlias == "" {
			result.WriteString("状态: 已保存 token，但未设置学校别名")
		} else if info, err := zanao.NewZanaoClient(auth.Token, auth.SchoolAlias).GetUserInfo(); err != nil {
			result.WriteString("状态: 校验失败 (" + err.Error() + ")")
		} else {
			result.WriteString("状态: 已登录 (" + info.FriendlyText() + ")")
		}

		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: result.String()}},
		}, nil
	})
}

// WeChatLoginTool 生成赞哦微信授权登录链接工具。
func WeChatLoginTool(s *mcp.Server) {
	s.AddTool(&mcp.Tool{
		Name:        "campus_market_wechat_login",
		Description: "启动微信授权登录：生成微信登录链接（weixin://dl/business/?t=...）和 code。请让用户用微信打开该链接并授权，然后调用 campus_market_wechat_login_check（传入 code）完成登录。不需要密码。Windows 下若小程序显示登录成功但网页状态仍为等待，会自动从本地微信小程序登录响应中提取 token。",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"school_alias": map[string]interface{}{
					"type":        "string",
					"description": "学校别名（如 scu），可选；不填则登录成功后从账号自动识别",
				},
			},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			SchoolAlias string `json:"school_alias"`
		}
		if len(req.Params.Arguments) > 0 {
			_ = json.Unmarshal(req.Params.Arguments, &args)
		}
		sess, err := zanao.StartWeChatLogin(args.SchoolAlias)
		if err != nil {
			return nil, err
		}
		wxLoginMu.Lock()
		wxLoginSessions[sess.Code] = sess
		wxLoginMu.Unlock()

		text := "请用微信打开下面的链接完成授权（在微信中发送给“文件传输助手”后点击，或粘贴到浏览器地址栏）：\n" +
			sess.URL + "\n\n" +
			"若链接未能拉起微信小程序，也可直接在微信中打开“赞哦校园集市”小程序（Windows 下会自动读取本地小程序登录结果）。\n" +
			"登录 code: " + sess.Code + "\n" +
			"用户授权后，请调用 campus_market_wechat_login_check 并传入 code=\"" + sess.Code + "\"（以及可选 school_alias）完成登录。\n" +
			"注意：链接可能数分钟内过期；若提示过期，请重新调用本工具生成新链接。"
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: text}},
		}, nil
	})
}

// WeChatLoginCheckTool 查询微信授权状态并在成功后保存登录态。
func WeChatLoginCheckTool(s *mcp.Server) {
	s.AddTool(&mcp.Tool{
		Name:        "campus_market_wechat_login_check",
		Description: "检查微信授权登录是否完成。传入 campus_market_wechat_login 返回的 code（可选 wait_seconds 最多等待 120 秒）；若 status=2 则获取 token 并保存登录态（未传 school_alias 时优先使用微信登录响应中识别到的学校别名）。若仍在等待（status=1），请让用户在微信中完成授权后再次调用；过期（status=3）请重新调用 campus_market_wechat_login。",
		InputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"code": map[string]interface{}{
					"type":        "string",
					"description": "campus_market_wechat_login 返回的登录 code",
				},
				"school_alias": map[string]interface{}{
					"type":        "string",
					"description": "学校别名（如 scu），可选；不填则尝试自动识别",
				},
				"wait_seconds": map[string]interface{}{
					"type":        "integer",
					"description": "可选：最多等待多少秒（0-120，默认 0 表示立即返回一次查询结果）",
				},
			},
			"required": []string{"code"},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			Code        string `json:"code"`
			SchoolAlias string `json:"school_alias"`
			WaitSeconds int    `json:"wait_seconds"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		code := strings.TrimSpace(args.Code)
		if code == "" {
			return nil, fmt.Errorf("code 不能为空")
		}
		wxLoginMu.Lock()
		sess := wxLoginSessions[code]
		wxLoginMu.Unlock()
		if sess == nil {
			return nil, fmt.Errorf("未找到登录会话，请先调用 campus_market_wechat_login 获取新的登录链接")
		}

		waitSeconds := args.WaitSeconds
		if waitSeconds < 0 {
			waitSeconds = 0
		}
		if waitSeconds > 120 {
			waitSeconds = 120
		}
		deadline := time.Now().Add(time.Duration(waitSeconds) * time.Second)
		var status int
		var token, detectedAlias string
		for {
			var err error
			status, token, detectedAlias, err = sess.Check()
			if err != nil {
				return nil, err
			}
			if status != 1 || !time.Now().Before(deadline) {
				break
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
			}
		}
		var text string
		switch status {
		case 1:
			text = "仍在等待微信授权。请让用户在微信中打开登录链接并确认授权，然后再次调用本工具。"
		case 3:
			wxLoginMu.Lock()
			delete(wxLoginSessions, code)
			wxLoginMu.Unlock()
			text = "登录链接已过期，请重新调用 campus_market_wechat_login 生成新的登录链接。"
		case 2:
			if token == "" {
				return nil, fmt.Errorf("微信授权成功但未获取到 token")
			}
			schoolAlias := strings.TrimSpace(args.SchoolAlias)
			if schoolAlias == "" {
				schoolAlias = detectedAlias
			}
			auth, err := zanao.WeChatLoginAndSave(token, schoolAlias)
			if err != nil {
				return nil, err
			}
			wxLoginMu.Lock()
			delete(wxLoginSessions, code)
			wxLoginMu.Unlock()

			var b strings.Builder
			b.WriteString("微信登录成功")
			if auth.SchoolAlias != "" {
				b.WriteString("，学校别名: " + auth.SchoolAlias)
			} else {
				b.WriteString("\n提示：未识别到学校别名，请设置 ZANAO_SCHOOL_ALIAS 环境变量（如 scu）后重试")
			}
			if auth.SchoolAlias != "" {
				if info, err := zanao.NewZanaoClient(auth.Token, auth.SchoolAlias).GetUserInfo(); err != nil {
					b.WriteString("\n警告：token 已保存，但校验失败: " + err.Error())
				} else {
					b.WriteString("\n登录校验通过：" + info.FriendlyText())
				}
			}
			text = b.String()
		default:
			text = fmt.Sprintf("未知的微信授权状态: %d，请重新调用 campus_market_wechat_login", status)
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: text}},
		}, nil
	})
}

// LogoutTool 退出登录工具
func LogoutTool(s *mcp.Server) {
	s.AddTool(&mcp.Tool{
		Name:        "campus_market_logout",
		Description: "清除本地保存的赞哦登录 token（环境变量 ZANAO_TOKEN 若已设置仍然生效）",
		InputSchema: map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{},
			"required":   []string{""},
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := zanao.ClearSavedAuth(); err != nil {
			return nil, err
		}
		text := "已清除本地保存的登录 token"
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: text}},
		}, nil
	})
}
