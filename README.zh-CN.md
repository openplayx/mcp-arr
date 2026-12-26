# mcp-arr

[English](README.md) | 简体中文

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

[OpenPlayX](https://github.com/openplayx/openplayx) 的外部服务，把你自己的
[Sonarr](https://sonarr.tv)（剧集）和 [Radarr](https://radarr.video)（电影）接入为 MCP 服务：
查看媒体库、缺少的内容和即将播出的内容，也可以添加新片。单个 Go 程序，两个软件可以只接一个。

- 通过 `POST /mcp` 提供 MCP Streamable HTTP（无状态 JSON-RPC，Bearer Token）。
- `/healthz` 不需要 Token。
- 需要 Sonarr v4 或 Radarr v5 及以上版本（`/api/v3`）。

## 工具

| 工具 | 只读 | 作用 |
|---|---|---|
| `get_status` | 是 | 版本、画质配置、根目录及剩余空间 |
| `list_library` | 是 | 媒体库中的内容，可按名称筛选 |
| `list_missing` | 是 | 已上映或播出但还没有文件的内容 |
| `get_calendar` | 是 | 未来几天的上映和播出（最多 90 天） |
| `list_queue` | 是 | 正在下载和导入的内容 |
| `list_files` | 是 | 某个内容已完成的文件，含 `relative_path` |
| `find_new_title` | 是 | 查找可添加的内容（只查资料） |
| `add_title` | 否 | 添加并持续关注；`search_now` 会同时开始搜索 |
| `search_releases` | 否 | 立即搜索某个内容或某一季 |
| `set_quality_profile` | 否 | 修改某个内容的画质配置 |

所有非只读工具都由 OpenPlayX 先请用户确认。没有任何工具会删除内容或文件。
本服务不自带也不推荐任何索引站或下载来源，只使用你在 Sonarr 和 Radarr 中自己配置的来源。

### 播放下载完成的文件

请把 Sonarr 和 Radarr 的根目录放在同一个共享的观看目录里，并把 `MEDIA_ROOT` 设为该目录（按 Sonarr 和 Radarr 看到的路径填写）：

```text
/data/media                通过 SMB 共享，共享名 movie（MEDIA_ROOT）
├── downloads/             未完成和做种中的文件
├── series/                Sonarr 根目录
└── movies/                Radarr 根目录
```

在 OpenPlayX Connector 中编辑本服务，在 **下载完成后在哪里观看** 选择对应的 SMB、WebDAV 或 SFTP 服务，
再填写共享文件夹（这里是 `movie`）。App 会直接播放 `<文件夹>/<relative_path>`。
下载目录和媒体库在同一个文件系统时，Sonarr 和 Radarr 还能用硬链接代替复制。

## 快速开始

```bash
cd deploy
cp env.example .env      # 填写 Token、地址和 API Key
docker compose up -d --build
curl -s http://127.0.0.1:18830/healthz
```

然后在 OpenPlayX Connector 中添加 `http://<主机>:18830` 和 Token，或在 App 的 **AI → 外部能力** 中添加。
超出局域网使用时，请在前面加 HTTPS。

## 配置

| 变量 | 含义 |
|---|---|
| `MCP_TOKEN` | 客户端使用的 Bearer Token，至少 16 个字符 |
| `SONARR_URL`、`SONARR_API_KEY` | 网页地址（可带 URL Base）和 API Key |
| `RADARR_URL`、`RADARR_API_KEY` | Radarr 的同类配置 |
| `MEDIA_ROOT` | Sonarr 和 Radarr 看到的共享媒体目录；不填则文件不带 `relative_path` |
| `LISTEN` | 监听地址，默认 `127.0.0.1:8830`（镜像内为 `:8830`） |

密钥也可以从文件读取：`MCP_TOKEN_FILE`、`SONARR_API_KEY_FILE`、`RADARR_API_KEY_FILE`。
API Key 只以请求头发往所配置的地址。日志不记录密钥、片名和搜索词，返回结果不含绝对路径。

## 开发

```bash
scripts/check.sh     # gofmt、go vet 和测试（使用模拟的 Sonarr 与 Radarr）
```

## 参与贡献

欢迎提交 Issue 和 Pull Request，见 [CONTRIBUTING.md](CONTRIBUTING.md)。
安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。

## 声明

请只下载你自己的，或已获授权的内容。本项目不托管、不分发任何媒体，与 Sonarr、Radarr 无关联。

## 许可证

[MIT](LICENSE)
