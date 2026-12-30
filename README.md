<h1 align="center">🖼️ Pixiv 每日排行榜小挂件</h1>
<p align="center">
    <a href="README.en.md">English</a>
    <br><br>
    想要在你的网站页面中添加一个 <b>Pixiv 每日排行榜</b> 的展示功能吗？现在，只需要一行代码即可实现！
    <a href="https://pixiv.mokeyjay.com/demo.html" target="_blank">在线预览</a>
</p>

## ✨ 特色
- 一行 `HTML` 代码即可调用，方便快捷
- 适配手机和电脑，支持滑动翻页。自适应宽高，推荐宽度 `240px`、高度 `380px` 或以上
- 点击图片可跳转到对应作品详情页
- 每日自动更新，图片缺失、数据损坏时自动修复，无需人工干预
- 单个可执行文件，无需安装任何依赖，镜像仅约 15 MB
- 图片可存储在本地，或 OSS、COS、R2 等兼容 S3 的对象存储
- 提供 API 服务，含有排行榜更新日期、缩略图 url 及详情页 url 等

## 🤔 如何使用
将这行代码添加到网页上即可
```html
<iframe src="https://pixiv.mokeyjay.com" style="width:240px; height:380px; border: 0"></iframe>
```

以 `Wordpress` 为例。首先进入后台，点击 外观 -> 小工具
向右边适当的位置添加一个 **文本** 或 **自定义HTML** 小工具，内容填写上述代码即可

[高级用法](doc/advance-usage.md)

## 🛠️ 如何部署
想要自己定制代码？嫌我提供的服务太慢？你也可以轻松拥有完全属于自己的小挂件！
```shell
docker run -d --name pixiv -p 80:80 -v pixiv-data:/data ghcr.io/mokeyjay/pixiv-daily-ranking-widget
```

[部署文档](doc/deploy.md) | [配置项](doc/config.md)

## 🔌 API
`GET /api/ranking`，例如 <https://pixiv.mokeyjay.com/api/ranking>。支持跨域，可供前端直接调用；可用 `limit` 参数限制数量

```json
{
  "date": "2026-12-23",
  "type": "",
  "updated_at": "2026-12-25T09:20:26+08:00",
  "data": [
    {
      "id": 153529523,
      "title": "作品标题",
      "url": "https://example.com/images/153529523_p0_master1200-afa286f7.jpg",
      "source_url": "https://i.pximg.net/c/480x960/img-master/img/…/153529523_p0_master1200.jpg",
      "artwork_url": "https://www.pixiv.net/artworks/153529523",
      "tags": ["标签"],
      "width": 2893,
      "height": 4093,
      "page_count": 1,
      "rank": 1,
      "yesterday_rank": 6,
      "user_id": 1039353,
      "user_name": "作者名称",
      "uploaded_at": 1797865226
    }
  ]
}
```

- `date` 为排行榜日期（可能是昨天或者前天，因为官方更新时间不一定）
- `url` 为可以直接展示的缩略图，`source_url` 为 Pixiv 原始地址（有防盗链）
- `yesterday_rank` 为 `0` 表示昨天没有上榜
- 首次启动、数据尚未就绪时返回 `503`

> 旧版接口 `?r=api/pixiv-json` 和 `?r=api/source-json` 仍可继续使用，返回格式不变。新接入请使用 `/api/ranking`

## 🆙 升级指南
### 从 6.x 升级到 7.0
7.0 使用 Go 完全重写，**不兼容旧版本的配置文件和数据目录**，请按[部署文档](doc/deploy.md)重新部署。页面上的 `iframe` 代码及 API 不受影响

| 6.x | 7.0 |
|---|---|
| `config.php` | [环境变量](doc/config.md) |
| `/var/www/html/storage` | `/data` |
| `php index.php -j=refresh` | `/pixiv-widget refresh`（通常不需要） |
| `php index.php -j=clear-log`、日志文件 | 日志输出到标准错误，使用 `docker logs` 查看 |
| `DISABLE_WEB_JOB` | 已移除，更新由程序自行调度 |
| `IMAGE_HOSTING_EXTEND_*` | 已移除，对应的图床均不再支持 |

## 🌟 更新日志
### 7.0
#### 新增
- 使用 Go 完全重写，不再需要 PHP、Nginx 和 crontab，空闲时仅占用十几 MB 内存
- 自愈机制：图片缺失自动补齐、数据损坏自动重建、更新中断后从断点继续、失败后指数退避重试
- 单张图片下载或上传失败时，不再导致整个排行榜更新失败
- 持续出错的图床会被自动熔断；前端加载图片失败时自动切换到保底地址
- 对象存储图床，支持 OSS、COS、R2 等所有兼容 S3 协议的服务
- 新的数据接口 `/api/ranking`，旧接口继续可用
- 健康检查接口 `/healthz`
- `PIXIV_PHPSESSID` 配置项，可显示仅限登录用户查看的作品
- 重写前端，优先适配移动端：滑动翻页跟手且首尾循环，手指触碰时显示排名、标题和作者，横向空间充裕时并排显示多个作品
- 演示页可一键复制嵌入代码
#### 优化
- 并发下载图片，首次启动通常几秒内即可就绪
- 连续上榜的作品不再重复下载和上传
- `URL` 不再是必填项
- 挂件不在屏幕内时停止自动播放，节省流量和电量
- 镜像以非 root 用户运行，且不含 shell
#### 修复
- url 参数 `color` 可被用于注入任意代码的问题
- 访问 Pixiv 和图床时不校验 HTTPS 证书的问题
- 日志等内部文件可被直接访问的问题
- 高并发下可能重复更新的问题
#### 其他
- 移除通过访客访问来触发更新的功能。它原本用于不支持 cron 的虚拟主机，现在更新由程序自行调度
- 移除已经失效的 58、愛上傳、猫盒、贴图库图床，以及薄荷、sm.ms 图床

[历史更新日志](doc/log.md)

## 👨‍💻 关于作者
常用 ID [mokeyjay](https://www.mokeyjay.com)，热爱 IT 与 ACG 的学渣
