# ZanaoMCP

一个用于赞哦校园集市平台的 Model Context Protocol (MCP) 服务器，允许 AI 助手与赞哦校园集市进行交互。

## 功能特性

- **帖子浏览**：获取帖子列表、热门帖子、搜索帖子
- **帖子操作**：发布帖子、点赞/取消点赞、修改帖子状态
- **评论管理**：查看评论、发表评论、点赞/取消点赞评论、删除评论
- **用户信息**：获取用户信息、消息通知
- **分类浏览**：获取帖子分类列表

## 安装

### 方法一、下载二进制

从 [Releases](https://github.com/jeanhua/ZanaoMCP/releases) 页面下载最新版本的二进制文件。

### 方法二、从源码构建

#### 前提条件

- Go 1.25.0 或更高版本

```bash
git clone https://github.com/jeanhua/ZanaoMCP.git
cd ZanaoMCP
go build -o zanao-mcp
```

## 配置

### 方式一：直接登录（推荐）

支持微信授权登录与手机号/用户名 + 密码登录，登录态保存在本地配置文件（默认 `<用户配置目录>/zanao/config.json`，可用 `ZANAO_CONFIG` 指定），与 ZanaoCLI 共用：

**微信授权登录（MCP 工具）**

1. 调用 `campus_market_wechat_login`，获取形如 `weixin://dl/business/?t=...` 的登录链接和登录 code；
2. 在微信中打开该链接并确认授权；
3. 调用 `campus_market_wechat_login_check` 并传入 `code`。若返回“仍在等待”，请稍后再次调用（小程序显示登录成功后通常即可完成；Windows 下若网页 logincheck 仍为等待，会自动从本地微信小程序登录响应中读取新 token，并尝试自动识别学校别名；链接无法拉起时也可直接在微信中打开“赞哦校园集市”小程序）；若过期，重新调用 `campus_market_wechat_login`。

**账号密码登录**

MCP 也支持通过 `campus_market_login` 工具使用手机号/用户名 + 密码登录；也可以先在终端用 ZanaoCLI 登录：

```bash
zanao login --wechat --school scu
# 或
zanao login --username 13800000000 --school scu
```

登录后直接启动 MCP 即可，无需再配置 token。

> 注意：官方 App / 小程序 / 网页端都没有“短信验证码登录”接口。已探测到的短信接口 `/tutor-api/sms/codesend`、`/tutor-api/sms/codeverify` 需要在已登录状态下调用，用于手机号验证，而不是登录。

### 方式二：环境变量

| 环境变量 | 说明 | 示例 |
|---------|------|------|
| `ZANAO_TOKEN` | 赞哦平台的用户 Token（优先于本地配置） | `your_token_here` |
| `ZANAO_SCHOOL_ALIAS` | 学校别名（优先于本地配置） | `scu` |
| `ZANAO_USERNAME` | 可选：无 token 时自动登录的手机号/用户名 | `13800000000` |
| `ZANAO_PASSWORD` | 可选：自动登录密码 | `your_password` |

> Token 失效（errno=20）时，MCP 会优先通过 App 端 `/app/checkuser` 刷新 token 并重试；若配置了 `ZANAO_USERNAME` / `ZANAO_PASSWORD` 也会自动重新登录。

### 获取 Token（抓包方式）

1. 登录**赞哦电脑端微信小程序**
2. 在抓包工具中(推荐Fiddler Classic)查看网络请求
3. 从请求头中找到 `X-Sc-Od` 字段

### 在 Claude Desktop 中使用

在 Claude Desktop 配置文件中添加：

**macOS**: `~/Library/Application Support/Claude/claude_desktop_config.json`

**Windows**: `%APPDATA%/Claude/claude_desktop_config.json`

```json
{
  "mcpServers": {
    "zanao campus market": {
      "command": "/path/to/zanao-mcp",
      "env": {
        "ZANAO_TOKEN": "your_token",
        "ZANAO_SCHOOL_ALIAS": "your_school_alias, e.g. scu"
      }
    }
  }
}
```

![hot](./docs/hot.png)

![comment](./docs/comment.png)

## 可用工具

### 帖子相关

| 工具名 | 描述 |
|-------|------|
| `list_posts` | 获取帖子列表，支持分页 |
| `hot_posts` | 获取热门帖子列表 |
| `search_posts` | 在当前分类搜索帖子 |
| `search_history_posts` | 搜索历史帖子 |
| `thread_info` | 获取帖子详情（含图片链接） |
| `create_post` | 发布新帖子 |
| `like_post` | 点赞帖子 |
| `unlike_post` | 取消点赞帖子 |
| `change_post_status` | 修改帖子状态 |

> 帖子类接口返回的图片在文本输出中形如 `[图片: https://... https://...]`，JSON 字段为 `img_paths`（数组）和 `headimgurl`（头像），均已补全为可直接访问的完整 https 链接（相对路径会自动加上 `https://b1.cdn.zanao.com/` 前缀）。
>
> 注意：赞哦图床禁止直接访问原图（不带样式后缀返回 403），链接末尾的 `@!common` 是必需的样式参数，请勿去掉。`@!common` 为官方网页端使用的规格，保留原始宽高比、长边最高 1080、不裁剪（部分图片自带头像样式 `@!sm_w100_h100` 则会原样保留）。

### 评论相关

| 工具名 | 描述 |
|-------|------|
| `get_comments` | 获取帖子评论列表 |
| `post_comment` | 发表评论 |
| `delete_comment` | 删除评论 |
| `like_comment` | 点赞评论 |
| `unlike_comment` | 取消点赞评论 |

### 用户相关

| 工具名 | 描述 |
|-------|------|
| `campus_market_get_user_info` | 获取当前用户信息 |
| `campus_market_get_messages` | 获取用户消息列表 |
| `campus_market_get_categories` | 获取帖子分类列表 |

### 鉴权相关

| 工具名 | 描述 |
|-------|------|
| `campus_market_login` | 手机号/用户名 + 密码登录并保存 token（与 CLI 共用配置） |
| `campus_market_wechat_login` | 生成微信授权登录链接与 code |
| `campus_market_wechat_login_check` | 查询微信授权状态，成功后保存 token |
| `campus_market_auth_status` | 查看当前登录状态与校验结果 |
| `campus_market_logout` | 清除本地保存的登录 token |

## 项目结构

```
ZanaoMCP/
├── main.go           # 程序入口
├── server/           # MCP 服务器实现
│   └── server.go
├── tools/            # MCP 工具定义
│   ├── post.go       # 帖子相关工具
│   ├── comment.go    # 评论相关工具
│   ├── user.go       # 用户相关工具
│   ├── auth.go       # 登录/登录状态/退出工具
│   └── client.go     # 客户端初始化（环境变量 / 本地配置 / 自动登录）
└── zanao/            # 赞哦 API 客户端
    ├── zanao.go      # 客户端实现（含 errno=20 自动刷新重试）
    ├── model.go      # 数据模型
    ├── header.go     # 小程序端请求头配置
    ├── sign.go       # App 端请求签名（X-Sc-Ah）
    ├── app.go        # App 端登录/刷新接口
    ├── wechat.go     # 微信授权登录（授权链接 + 状态轮询）
    ├── wechat_scan*.go # Windows 下从微信小程序运行时提取登录 token 的兜底实现
    └── auth.go       # 登录态解析与本地配置
```

## 许可证

[MIT License](LICENSE)

## 贡献

欢迎提交 Issue 和 Pull Request！

## 免责声明

本项目为第三方开源项目，与赞哦官方无关。使用本项目时请遵守赞哦平台的使用条款和相关法律法规，作者不承担任何因使用本项目而导致的问题。
