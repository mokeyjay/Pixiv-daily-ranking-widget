# 配置项
所有配置均通过环境变量设置，全部可以留空。配置有误时程序会拒绝启动，并一次性列出所有问题

| 名称 | 默认值 | 说明 |
|---|---|---|
| `URL` | 自动推断 | 对外访问地址，例如 `https://example.com/pixiv/`。部署在反向代理的子路径下时建议填写 |
| `LIMIT` | `50` | 展示和缓存的作品数量，范围 1-500。例如设为 `10` 即可做出 Top10 的效果。无法查看的作品会被跳过，不会用后面的名次补位，因此实际数量可能略少 |
| `RANKING_TYPE` | 空 | 排行榜类型。留空为综合，`illust` 为插画，`manga` 为漫画 |
| `BACKGROUND_COLOR` | `transparent` | 背景颜色，支持任意 CSS 颜色值 |
| `SERVICE` | `true` | 是否对外提供服务。为 `true` 时，任何人都可以通过 url 参数临时修改背景颜色和数量 |
| `IMAGE_HOSTING` | `local` | 图床，见下文 |
| `PROXY` | 空 | 访问 Pixiv 时使用的代理，例如 `127.0.0.1:1080`、`socks5://127.0.0.1:1080`。不会用于上传图片到图床 |
| `PIXIV_PHPSESSID` | 空 | Pixiv 的登录 cookie，用于获取仅限登录用户查看的作品，见下文 |
| `COMPRESS` | `true` | 压缩缩略图，在几乎不损失画质的前提下减小 50% 左右的体积 |
| `CLEAR_OVERDUE` | `true` | 自动删除下榜超过 24 小时的图片，包括本地和对象存储中的 |
| `REFRESH_INTERVAL` | `30m` | 检查更新的间隔，最小 `1m`。已有最新数据时不会产生网络请求 |
| `HEADER_SCRIPT` | 空 | 放置在页面 `<head>` 中的 js 代码，通常用来放置统计代码。无需 `<script>` 标签 |
| `LOG_LEVEL` | `info` | 日志级别：`debug`、`info`、`warn`、`error` |
| `LISTEN` | `:8080`（镜像内为 `:80`） | 监听地址 |
| `DATA_DIR` | `data`（镜像内为 `/data`） | 数据目录 |

> 未设置 `PROXY` 时，会遵循 `HTTPS_PROXY`、`NO_PROXY` 等标准环境变量

## 仅限登录用户查看的作品
排行榜中偶尔会有几个作品仅限登录用户查看，默认会跳过它们。如需显示，请在浏览器中登录 Pixiv，按 `F12` 打开开发者工具，在 应用（Application）-> Cookie -> `https://www.pixiv.net` 中找到 `PHPSESSID`，将它的值填入 `PIXIV_PHPSESSID`

- 开启后，这些作品会展示给所有访客，这可能违背作者的意愿，请自行斟酌
- 它等同于你的登录凭证，请勿泄露，建议使用小号。程序只会在获取排行榜时将它发送给 `www.pixiv.net`，不会写入日志和数据文件
- 在浏览器中退出登录会使它失效。失效后会自动以访客身份获取排行榜，并在日志中提醒，不影响其他作品
- 更换后需要重启程序，随后会立即重新获取当天的排行榜

## 图床
| 名称 | 说明 |
|---|---|
| `local` | 图片存储在数据目录中，由本程序直接提供 |
| `s3` | 兼容 S3 协议的对象存储，见下文 |

可以用英文逗号分隔多个图床，例如 `s3,local`。程序会按顺序尝试，前一个上传失败时使用下一个

如果所有图床都失败，会暂时使用 `i.pixiv.re` 提供的反向代理地址，并在之后自动重试

### 对象存储
启用 `s3` 图床时需要以下配置

| 名称 | 默认值 | 说明 |
|---|---|---|
| `S3_ENDPOINT` | 必填 | 接口地址，不含 bucket |
| `S3_BUCKET` | 必填 | bucket 名称 |
| `S3_ACCESS_KEY` | 必填 | 访问密钥 ID |
| `S3_SECRET_KEY` | 必填 | 访问密钥 |
| `S3_PUBLIC_URL` | 必填 | 图片的公开访问地址，通常是绑定到 bucket 的自定义域名或 CDN 域名，例如 `https://img.example.com` |
| `S3_REGION` | 自动获取 | 区域。如果密钥没有查询 bucket 区域的权限，则需要填写 |
| `S3_PREFIX` | `pixiv` | 存放图片的目录 |
| `S3_ADDRESSING_STYLE` | `auto` | bucket 的寻址方式：`path`、`virtual`，或 `auto` 自动判断 |

常见服务的填写方式

| 服务 | `S3_ENDPOINT` | `S3_REGION` | `S3_ADDRESSING_STYLE` |
|---|---|---|---|
| 阿里云 OSS | `https://s3.oss-cn-hangzhou.aliyuncs.com` | `cn-hangzhou` | `virtual` |
| 腾讯云 COS | `https://cos.ap-guangzhou.myqcloud.com` | `ap-guangzhou` | `virtual` |
| Cloudflare R2 | `https://<账户 ID>.r2.cloudflarestorage.com` | `auto` | `path` |
| Amazon S3 | `https://s3.us-east-1.amazonaws.com` | `us-east-1` | `virtual` |

- bucket 中的图片需要允许公共读，否则访客无法看到图片。如果上传后无法公开访问，日志中会有提示
- 密钥只需要上传和删除对象的权限，建议单独创建，并仅授权 `S3_PREFIX` 目录
- 程序只会删除自己上传过的图片。多个使用不同数据目录的实例共用一个 bucket 时，请设置不同的 `S3_PREFIX`
