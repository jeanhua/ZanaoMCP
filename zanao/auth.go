package zanao

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// APIError 表示赞哦接口返回的业务错误。
type APIError struct {
	ErrNo  int
	ErrMsg string
}

func (e *APIError) Error() string {
	switch e.ErrNo {
	case 20:
		if e.ErrMsg != "" {
			return fmt.Sprintf("登录已失效或未登录，请先登录（errno=20: %s）", e.ErrMsg)
		}
		return "登录已失效或未登录，请先登录（errno=20）"
	case 6:
		return fmt.Sprintf("签名校验失败（errno=6: %s）", e.ErrMsg)
	case 30:
		return fmt.Sprintf("未加入学校社区或学校别名无效（errno=30: %s）", e.ErrMsg)
	}
	if e.ErrMsg != "" {
		return fmt.Sprintf("API error: %s (errno=%d)", e.ErrMsg, e.ErrNo)
	}
	return fmt.Sprintf("API error (errno=%d)", e.ErrNo)
}

// IsErrNo 判断错误是否为指定的业务错误码。
func IsErrNo(err error, no int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.ErrNo == no
}

// Auth 为本地保存的登录态（CLI 与 MCP 共用同一份配置文件）。
type Auth struct {
	Token       string    `json:"token"`
	SchoolAlias string    `json:"school_alias"`
	Username    string    `json:"username,omitempty"`
	UpdatedAt   time.Time `json:"updated_at,omitempty"`
}

// ConfigPath 返回本地配置文件路径。
// 可通过 ZANAO_CONFIG 环境变量指定，否则使用系统用户配置目录下的 zanao/config.json。
func ConfigPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("ZANAO_CONFIG")); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "zanao", "config.json"), nil
}

// LoadConfig 读取本地登录配置，文件不存在时返回空配置。
func LoadConfig() (Auth, error) {
	p, err := ConfigPath()
	if err != nil {
		return Auth{}, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return Auth{}, nil
		}
		return Auth{}, err
	}
	var a Auth
	if err := json.Unmarshal(b, &a); err != nil {
		return Auth{}, fmt.Errorf("解析配置文件 %s 失败: %w", p, err)
	}
	return a, nil
}

// SaveConfig 将登录态写入本地配置文件（权限 0600）。
func SaveConfig(a Auth) error {
	p, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	a.UpdatedAt = time.Now()
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// ResolveAuth 汇总登录态：环境变量优先，其次为本地配置文件。
// 支持的环境变量：ZANAO_TOKEN、ZANAO_SCHOOL_ALIAS、ZANAO_USERNAME。
func ResolveAuth() Auth {
	cfg, _ := LoadConfig()
	if v := strings.TrimSpace(os.Getenv("ZANAO_TOKEN")); v != "" {
		cfg.Token = v
	}
	if v := strings.TrimSpace(os.Getenv("ZANAO_SCHOOL_ALIAS")); v != "" {
		cfg.SchoolAlias = v
	}
	if v := strings.TrimSpace(os.Getenv("ZANAO_USERNAME")); v != "" {
		cfg.Username = v
	}
	return cfg
}

// LoginAndSave 使用手机号/用户名 + 密码调用 App 登录接口，获取 token 后保存到本地配置。
// 若未指定学校别名，会尝试通过 /app/checkuser 自动识别。
func LoginAndSave(username, password, schoolAlias string) (Auth, error) {
	username = strings.TrimSpace(username)
	schoolAlias = strings.TrimSpace(schoolAlias)
	if username == "" {
		return Auth{}, fmt.Errorf("用户名/手机号不能为空")
	}
	if password == "" {
		return Auth{}, fmt.Errorf("密码不能为空")
	}

	token, err := AppLogin(username, password)
	if err != nil {
		return Auth{}, err
	}

	// 与 App 端登录成功后行为一致：调用 /app/checkuser 刷新 token 并获取学校别名。
	if info, err := AppCheckUser(token, schoolAlias); err == nil {
		if schoolAlias == "" && info.CommunityInfo.AliasName != "" {
			schoolAlias = info.CommunityInfo.AliasName
		}
		if info.RefreshToken != "" {
			token = info.RefreshToken
		}
	}

	a := Auth{
		Token:       token,
		SchoolAlias: schoolAlias,
		Username:    username,
		UpdatedAt:   time.Now(),
	}
	if err := SaveConfig(a); err != nil {
		return a, err
	}
	return a, nil
}

// ClearSavedAuth 清除本地配置中的 token（保留学校别名，方便下次登录）。
func ClearSavedAuth() error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	if cfg.Token == "" && cfg.Username == "" {
		return nil
	}
	cfg.Token = ""
	cfg.Username = ""
	return SaveConfig(cfg)
}

// EnsureAuth 解析登录态；若本地无 token，但设置了 ZANAO_USERNAME 与 ZANAO_PASSWORD，
// 会自动调用 App 登录接口登录并保存。
func EnsureAuth() (Auth, error) {
	a := ResolveAuth()
	if a.Token != "" {
		return a, nil
	}
	u := strings.TrimSpace(os.Getenv("ZANAO_USERNAME"))
	p := os.Getenv("ZANAO_PASSWORD")
	if u != "" && p != "" {
		if _, err := LoginAndSave(u, p, a.SchoolAlias); err != nil {
			return Auth{}, err
		}
		return ResolveAuth(), nil
	}
	return a, nil
}

// MaskToken 将 token 脱敏用于展示。
func MaskToken(token string) string {
	if token == "" {
		return "(空)"
	}
	if len(token) <= 10 {
		return "******"
	}
	return token[:6] + "..." + token[len(token)-4:]
}

// persistRefreshedToken 在 token 刷新后回写本地配置。
// 仅当配置中的 token 与旧 token 一致（且未通过 ZANAO_TOKEN 环境变量覆盖）时才写入。
func persistRefreshedToken(oldToken, newToken, alias, username string) {
	if newToken == "" {
		return
	}
	if strings.TrimSpace(os.Getenv("ZANAO_TOKEN")) != "" {
		return
	}
	cfg, err := LoadConfig()
	if err != nil {
		return
	}
	if cfg.Token != oldToken {
		return
	}
	cfg.Token = newToken
	if cfg.SchoolAlias == "" && alias != "" {
		cfg.SchoolAlias = alias
	}
	if cfg.Username == "" && username != "" {
		cfg.Username = username
	}
	_ = SaveConfig(cfg)
}
