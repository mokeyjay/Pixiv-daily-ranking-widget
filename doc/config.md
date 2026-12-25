# 配置项
所有配置均通过环境变量设置，全部可以留空。配置有误时程序会拒绝启动，并一次性列出所有问题

| 名称 | 默认值 | 说明 |
|---|---|---|
| `URL` | 自动推断 | 对外访问地址，例如 `https://example.com/pixiv/`。部署在反向代理的子路径下时建议填写 |
| `LIMIT` | `50` | 展示和缓存的作品数量，范围 1-500。例如设为 `10` 即可做出 Top10 的效果 |
| `RANKING_TYPE` | 空 | 排行榜类型。留空为综合，`illust` 为插画，`manga` 为漫画 |
| `BACKGROUND_COLOR` | `transparent` | 背景颜色，支持任意 CSS 颜色值 |
| `SERVICE` | `true` | 是否对外提供服务。为 `true` 时，任何人都可以通过 url 参数临时修改背景颜色和数量 |
| `IMAGE_HOSTING` | `local` | 图床，见下文 |
| `SEE_TOKEN` | 空 | S.EE 图床的 token |
| `PROXY` | 空 | 访问 Pixiv 时使用的代理，例如 `127.0.0.1:1080`、`socks5://127.0.0.1:1080`。不会用于上传图片到图床 |
| `COMPRESS` | `true` | 压缩缩略图，在几乎不损失画质的前提下减小 50% 左右的体积 |
| `CLEAR_OVERDUE` | `true` | 自动删除下榜超过 24 小时的本地图片 |
| `REFRESH_INTERVAL` | `30m` | 检查更新的间隔，最小 `1m`。已有最新数据时不会产生网络请求 |
| `HEADER_SCRIPT` | 空 | 放置在页面 `<head>` 中的 js 代码，通常用来放置统计代码。无需 `<script>` 标签 |
| `LOG_LEVEL` | `info` | 日志级别：`debug`、`info`、`warn`、`error` |
| `LISTEN` | `:8080`（镜像内为 `:80`） | 监听地址 |
| `DATA_DIR` | `data`（镜像内为 `/data`） | 数据目录 |

> 未设置 `PROXY` 时，会遵循 `HTTPS_PROXY`、`NO_PROXY` 等标准环境变量

## 图床
| 名称 | 说明 |
|---|---|
| `local` | 图片存储在数据目录中，由本程序直接提供 |
| `see` | [S.EE](https://s.ee)，即原来的 sm.ms。需要在 `SEE_TOKEN` 中填写 [API 密钥](https://s.ee/docs/zh-CN/developers/smms-compatibility/) |

可以用英文逗号分隔多个图床，例如 `see,local`。程序会按顺序尝试，前一个上传失败时使用下一个

如果所有图床都失败，会暂时使用 `i.pixiv.re` 提供的反向代理地址，并在之后自动重试
