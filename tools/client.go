package tools

import (
	"fmt"
	"strings"

	"github.com/jeanhua/ZanaoMCP/zanao"
)

func getClient() *zanao.ZanaoClient {
	// 登录态来源：环境变量 ZANAO_TOKEN / ZANAO_SCHOOL_ALIAS > 本地配置（zanao login 保存，CLI 与 MCP 共用）。
	// 若仅提供 ZANAO_USERNAME + ZANAO_PASSWORD，会自动调用 App 登录接口获取 token。
	auth, err := zanao.EnsureAuth()
	if err != nil {
		return zanao.NewErrorClient(err)
	}
	if auth.Token == "" {
		return zanao.NewErrorClient(fmt.Errorf("未登录：请先调用 campus_market_wechat_login 微信授权登录，或运行 `zanao login` 登录，或设置 ZANAO_TOKEN / ZANAO_SCHOOL_ALIAS 环境变量（也可设置 ZANAO_USERNAME / ZANAO_PASSWORD 自动登录）"))
	}
	if strings.TrimSpace(auth.SchoolAlias) == "" {
		return zanao.NewErrorClient(fmt.Errorf("未设置学校别名：请运行 `zanao login --school <学校别名>`，或设置 ZANAO_SCHOOL_ALIAS 环境变量（例如：scu）"))
	}
	return zanao.NewZanaoClient(auth.Token, auth.SchoolAlias)
}
