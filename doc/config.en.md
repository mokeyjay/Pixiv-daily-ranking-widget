# Configuration
Everything is configured with environment variables, and all of them are optional. If something is wrong, the program refuses to start and lists all the problems at once

| Name | Default | Description |
|---|---|---|
| `URL` | Detected | Public address, e.g. `https://example.com/pixiv/`. Recommended when deployed under a sub-path of a reverse proxy |
| `LIMIT` | `50` | Number of artworks to display and cache, 1-500. For example, `10` makes a Top 10. Artworks that cannot be viewed are skipped and not replaced by lower ranks, so there may be slightly fewer |
| `RANKING_TYPE` | empty | Type of ranking. Empty for overall, `illust` for illustrations, `manga` for manga |
| `BACKGROUND_COLOR` | `transparent` | Background color, any CSS color value |
| `SERVICE` | `true` | Whether to provide external services. When `true`, anyone can temporarily change the background color and the number of artworks by URL parameters |
| `IMAGE_HOSTING` | `local` | Image hosts, see below |
| `PROXY` | empty | Proxy used to access Pixiv, e.g. `127.0.0.1:1080` or `socks5://127.0.0.1:1080`. Not used for uploading to image hosts |
| `PIXIV_PHPSESSID` | empty | Login cookie of Pixiv, used to fetch login-only artworks, see below |
| `COMPRESS` | `true` | Compress thumbnails to reduce the size by about 50% with almost no loss of quality |
| `CLEAR_OVERDUE` | `true` | Automatically delete images that left the ranking more than 24 hours ago, both local and in object storage |
| `REFRESH_INTERVAL` | `30m` | How often to check for updates, at least `1m`. No requests are made when the data is already up to date |
| `HEADER_SCRIPT` | empty | JavaScript placed in the `<head>` of the page, usually for analytics. Without `<script>` tags |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `LISTEN` | `:8080` (`:80` in the image) | Listening address |
| `DATA_DIR` | `data` (`/data` in the image) | Data directory |

> When `PROXY` is not set, standard environment variables such as `HTTPS_PROXY` and `NO_PROXY` are respected

## Login-only artworks
The ranking occasionally contains a few artworks that only logged-in users can view. They are skipped by default. To show them, log in to Pixiv in your browser, press `F12` to open the developer tools, find `PHPSESSID` under Application -> Cookies -> `https://www.pixiv.net`, and put its value in `PIXIV_PHPSESSID`

- These artworks will then be shown to all visitors, which may be against the wishes of their authors. Please use your own judgment
- It is equivalent to your login credentials, so keep it secret. Using a secondary account is recommended. It is only sent to `www.pixiv.net` when fetching the ranking, and never written to logs or data files
- Logging out in the browser invalidates it. The ranking is then fetched as a guest and a warning is logged, without affecting other artworks
- Restart the program after changing it. The ranking of the day is then fetched again immediately

## Image hosts
| Name | Description |
|---|---|
| `local` | Images are stored in the data directory and served by this program |
| `s3` | S3-compatible object storage, see below |

Separate multiple hosts with commas, e.g. `s3,local`. They are tried in order, moving on to the next one when an upload fails

If all hosts fail, the reverse proxy provided by `i.pixiv.re` is used temporarily, and uploads are retried automatically later

### Object storage
The `s3` image host needs the following

| Name | Default | Description |
|---|---|---|
| `S3_ENDPOINT` | required | API endpoint, without the bucket |
| `S3_BUCKET` | required | Name of the bucket |
| `S3_ACCESS_KEY` | required | Access key ID |
| `S3_SECRET_KEY` | required | Secret access key |
| `S3_PUBLIC_URL` | required | Public address of the images, usually a custom or CDN domain bound to the bucket, e.g. `https://img.example.com` |
| `S3_REGION` | Detected | Region. Required if the key is not allowed to query the region of the bucket |
| `S3_PREFIX` | `pixiv` | Directory to store the images in |
| `S3_ADDRESSING_STYLE` | `auto` | How the bucket is addressed: `path`, `virtual`, or `auto` to detect |

Common services

| Service | `S3_ENDPOINT` | `S3_REGION` | `S3_ADDRESSING_STYLE` |
|---|---|---|---|
| Amazon S3 | `https://s3.us-east-1.amazonaws.com` | `us-east-1` | `virtual` |
| Cloudflare R2 | `https://<account id>.r2.cloudflarestorage.com` | `auto` | `path` |
| Alibaba Cloud OSS | `https://s3.oss-cn-hangzhou.aliyuncs.com` | `cn-hangzhou` | `virtual` |
| Tencent Cloud COS | `https://cos.ap-guangzhou.myqcloud.com` | `ap-guangzhou` | `virtual` |

- Images in the bucket must be publicly readable, otherwise visitors cannot see them. A warning is logged if an uploaded image is not publicly accessible
- The key only needs permission to put and delete objects. It is recommended to create a dedicated one restricted to `S3_PREFIX`
- The program only deletes images it has uploaded itself. If instances with different data directories share a bucket, give each a different `S3_PREFIX`
