# mcp-arr

English | [简体中文](README.zh-CN.md)

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

An [OpenPlayX](https://github.com/openplayx/openplayx) external service that
connects your own [Sonarr](https://sonarr.tv) (series) and
[Radarr](https://radarr.video) (movies) as an MCP server: see your library,
what is missing and what comes next, and add titles. One Go binary, one or
both programs.

- MCP over Streamable HTTP at `POST /mcp` (stateless JSON-RPC, bearer token).
- `/healthz` needs no token.
- Needs Sonarr v4 or Radarr v5 or later (`/api/v3`).

## Tools

| Tool | Read-only | What it does |
|---|---|---|
| `get_status` | yes | Versions, quality profiles, root folders with free space |
| `list_library` | yes | Titles in the library, filter by name |
| `list_missing` | yes | Monitored titles that are out but have no file |
| `get_calendar` | yes | Releases of the next days (up to 90) |
| `list_queue` | yes | Downloads and imports in progress |
| `list_files` | yes | Finished files of one title, with `relative_path` |
| `find_new_title` | yes | Looks up a title to add (metadata only) |
| `add_title` | no | Adds and monitors a title; `search_now` also searches for it |
| `search_releases` | no | Searches for a title or one season now |
| `set_quality_profile` | no | Changes the quality profile of a title |

OpenPlayX asks the user to confirm every tool that is not read-only. No tool
deletes titles or files. This service neither includes nor recommends any
indexer or download source: it only uses what you set up in Sonarr and Radarr.

### Playing finished files

Keep the Sonarr and Radarr root folders inside one folder that you share for
watching, and set `MEDIA_ROOT` to that folder as Sonarr and Radarr see it:

```text
/data/media                shared over SMB as "movie"   (MEDIA_ROOT)
├── downloads/             unfinished and seeding files
├── series/                Sonarr root folder
└── movies/                Radarr root folder
```

In the OpenPlayX Connector, edit this service, choose the SMB, WebDAV or SFTP
service under **Watch finished downloads in** and enter the shared folder
(here `movie`). The App then plays `<folder>/<relative_path>` directly.
Keeping downloads and library on one file system also lets Sonarr and Radarr
hard-link files instead of copying them.

## Quick start

```bash
cd deploy
cp env.example .env      # token, addresses, API keys
docker compose up -d --build
curl -s http://127.0.0.1:18830/healthz
```

Then add `http://<host>:18830` with the token in the OpenPlayX Connector, or in
the App under **AI → 外部能力**. Put HTTPS in front for anything beyond your LAN.

## Configuration

| Variable | Meaning |
|---|---|
| `MCP_TOKEN` | Bearer token for clients, at least 16 characters |
| `SONARR_URL`, `SONARR_API_KEY` | Address of the web page (URL base allowed) and API key |
| `RADARR_URL`, `RADARR_API_KEY` | The same for Radarr |
| `MEDIA_ROOT` | Shared media folder as Sonarr and Radarr see it; without it files have no `relative_path` |
| `LISTEN` | Listen address, default `127.0.0.1:8830` (`:8830` in the image) |

Secrets can come from files: `MCP_TOKEN_FILE`, `SONARR_API_KEY_FILE`,
`RADARR_API_KEY_FILE`. API keys go only to the configured address, as a header.
Keys, titles and searches are never logged, and absolute paths are never returned.

## Develop

```bash
scripts/check.sh     # gofmt, go vet, tests with fake Sonarr and Radarr
```

## Contributing

Issues and pull requests are welcome, see [CONTRIBUTING.md](CONTRIBUTING.md).
Report security problems privately as described in [SECURITY.md](SECURITY.md).

## Disclaimer

Only download content that is yours or that you are authorized to download.
This project does not host or distribute any media and is not affiliated with
Sonarr or Radarr.

## License

[MIT](LICENSE)
