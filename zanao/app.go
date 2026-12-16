package zanao

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// App 端接口（http://api.app.zanao.com）登录流程，逆向自 APK 3.1.2。
// 关键点：请求头版本号必须与签名算法对应的 App 版本一致，否则服务端返回 errno=6 签名校验失败。
const (
	appAPIBase     = "http://api.app.zanao.com"
	appVersionCode = "312"
	appVersionName = "3.1.2"
	appHBVersion   = "212"
	appPlatform    = "android"
	appUserAgent   = "Mozilla/5.0 (Linux; Android 14; Pixel 8 Build/AP2A.240805.005; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/126.0.6478.122 Mobile Safari/537.36"
)

var appDeviceID = newDeviceID()

func newDeviceID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "zanao-" + hex.EncodeToString(b)
}

func randomDigits(n int) string {
	const digits = "0123456789"
	b := make([]byte, n)
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	for i := 0; i < n; i++ {
		b[i] = digits[int(buf[i])%len(digits)]
	}
	return string(b)
}

type appEnvelope struct {
	ErrNo  int             `json:"errno"`
	ErrMsg string          `json:"errmsg"`
	Data   json.RawMessage `json:"data"`
}

// appPost 发送带 App 签名的表单请求。
func appPost(path string, data map[string]string, token, alias string) (*appEnvelope, error) {
	td := strconv.FormatInt(time.Now().Unix(), 10)
	nd := randomDigits(20)
	ah := appMakeSign(data, nd, td)

	form := url.Values{}
	for k, v := range data {
		form.Set(k, v)
	}

	req, err := http.NewRequest(http.MethodPost, appAPIBase+path, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("X-Sc-Alias", alias)
	req.Header.Set("X-Sc-Token", token)
	req.Header.Set("X-Sc-Client", "app")
	req.Header.Set("X-Sc-Device", appDeviceID)
	req.Header.Set("X-Sc-Platform", appPlatform)
	req.Header.Set("X-Sc-Hb-V", appHBVersion)
	req.Header.Set("X-Sc-Nt-V", appVersionCode)
	req.Header.Set("X-Sc-Version", appVersionName)
	req.Header.Set("X-Sc-Nd", nd)
	req.Header.Set("X-Sc-Td", td)
	req.Header.Set("X-Sc-Ah", ah)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("User-Agent", appUserAgent)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("登录接口 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var env appEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("解析登录接口响应失败: %w (body: %s)", err, string(raw))
	}
	return &env, nil
}

// AppLogin 调用 App 端手机号/用户名密码登录接口 POST /user/loginpost。
// username 可直接传手机号（App 登录框占位符为“用户名/手机号”），password 为登录密码。
// 成功返回 user_token。
func AppLogin(username, password string) (string, error) {
	env, err := appPost("/user/loginpost", map[string]string{
		"username": username,
		"password": password,
	}, "", "")
	if err != nil {
		return "", err
	}
	if env.ErrNo != 0 {
		return "", &APIError{ErrNo: env.ErrNo, ErrMsg: env.ErrMsg}
	}

	var data struct {
		UserToken string `json:"user_token"`
	}
	if len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, &data); err != nil {
			return "", fmt.Errorf("解析登录响应失败: %w", err)
		}
	}
	if data.UserToken == "" {
		return "", fmt.Errorf("登录成功但响应中缺少 user_token")
	}
	return data.UserToken, nil
}

// AppCheckUserResult 为 App 端 /app/checkuser 响应中的关键字段。
// 该接口会返回新的 refresh_token（可直接替换原 token），以及社区（学校）信息。
type AppCheckUserResult struct {
	RefreshToken  string `json:"refresh_token"`
	CommunityInfo struct {
		AliasName string `json:"alias_name"`
	} `json:"community_info"`
}

// AppCheckUser 调用 App 端 /app/checkuser，校验 token 并刷新 token。
func AppCheckUser(token, alias string) (*AppCheckUserResult, error) {
	env, err := appPost("/app/checkuser", map[string]string{
		"cid": alias,
	}, token, alias)
	if err != nil {
		return nil, err
	}
	if env.ErrNo != 0 {
		return nil, &APIError{ErrNo: env.ErrNo, ErrMsg: env.ErrMsg}
	}
	var data AppCheckUserResult
	if len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, &data); err != nil {
			return nil, fmt.Errorf("解析 checkuser 响应失败: %w", err)
		}
	}
	return &data, nil
}
