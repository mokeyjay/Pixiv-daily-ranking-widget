# Configuration
Everything is configured with environment variables, and all of them are optional. If something is wrong, the program refuses to start and lists all the problems at once

| Name | Default | Description |
|---|---|---|
| `URL` | Detected | Public address, e.g. `https://example.com/pixiv/`. Recommended when deployed under a sub-path of a reverse proxy |
| `LIMIT` | `50` | Number of artworks to display and cache, 1-500. For example, `10` makes a Top 10 |
| `RANKING_TYPE` | empty | Type of ranking. Empty for overall, `illust` for illustrations, `manga` for manga |
| `BACKGROUND_COLOR` | `transparent` | Background color, any CSS color value |
| `SERVICE` | `true` | Whether to provide external services. When `true`, anyone can temporarily change the background color and the number of artworks by URL parameters |
| `IMAGE_HOSTING` | `local` | Image hosts, see below |
| `SEE_TOKEN` | empty | Token of the S.EE image host |
| `PROXY` | empty | Proxy used to access Pixiv, e.g. `127.0.0.1:1080` or `socks5://127.0.0.1:1080`. Not used for uploading to image hosts |
| `COMPRESS` | `true` | Compress thumbnails to reduce the size by about 50% with almost no loss of quality |
| `CLEAR_OVERDUE` | `true` | Automatically delete local images that left the ranking more than 24 hours ago |
| `REFRESH_INTERVAL` | `30m` | How often to check for updates, at least `1m`. No requests are made when the data is already up to date |
| `HEADER_SCRIPT` | empty | JavaScript placed in the `<head>` of the page, usually for analytics. Without `<script>` tags |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `LISTEN` | `:8080` (`:80` in the image) | Listening address |
| `DATA_DIR` | `data` (`/data` in the image) | Data directory |

> When `PROXY` is not set, standard environment variables such as `HTTPS_PROXY` and `NO_PROXY` are respected

## Image hosts
| Name | Description |
|---|---|
| `local` | Images are stored in the data directory and served by this program |
| `see` | [S.EE](https://s.ee), formerly sm.ms. Requires an [API key](https://s.ee/docs/developers/smms-compatibility/) in `SEE_TOKEN` |

Separate multiple hosts with commas, e.g. `see,local`. They are tried in order, moving on to the next one when an upload fails

If all hosts fail, the reverse proxy provided by `i.pixiv.re` is used temporarily, and uploads are retried automatically later
