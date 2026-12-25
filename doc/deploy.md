# 部署
> Pixiv 在中国大陆无法直接访问。如果部署在大陆境内，需要设置 `PROXY`

## Docker
```shell
docker run -d --name pixiv --restart unless-stopped -p 80:80 -v pixiv-data:/data ghcr.io/mokeyjay/pixiv-daily-ranking-widget
```
也可以使用 [compose.yaml](../compose.yaml)

启动后访问 `http://localhost/demo.html` 即可查看效果。首次启动需要几秒到几分钟来获取数据，期间会显示“排行榜更新中”

[所有配置项](config.md)

### 挂载宿主机目录
容器以 uid `65532` 运行。如果要挂载宿主机目录而不是数据卷，需要先给予写入权限
```shell
mkdir -p ./pixiv-data && sudo chown 65532:65532 ./pixiv-data
```

### 多个容器
在同一台机器上启用多个容器时，可以让它们挂载同一个 `/data`。只有一个容器会执行更新，其他容器会自动读取新数据

## 从源码构建
需要 [Go](https://go.dev/dl/) 1.27 或以上版本
```shell
git clone https://github.com/mokeyjay/Pixiv-daily-ranking-widget.git
cd Pixiv-daily-ranking-widget
go build ./cmd/pixiv-widget
URL=https://example.com/ ./pixiv-widget
```
默认监听 `8080` 端口，数据保存在当前目录的 `data` 中

## 反向代理
程序本身不提供 HTTPS，请使用 Nginx、Caddy 等反向代理。以 Nginx 部署在子路径 `/pixiv/` 下为例，此时应当设置 `URL=https://example.com/pixiv/`
```nginx
location /pixiv/ {
    proxy_pass http://127.0.0.1:8080/;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

## 更新机制
程序启动时及之后每 30 分钟会检查一次，自动完成以下工作，通常不需要干预：
- 新的排行榜发布后获取新数据，全部完成后才会替换旧数据
- 重新获取缺失的图片
- 失败后从 1 分钟开始逐步延长间隔重试，最长约 1 小时。期间继续展示旧数据

如需立即检查，可以执行
```shell
docker exec pixiv /pixiv-widget refresh
```

## 排查问题
```shell
docker logs pixiv
```
设置 `LOG_LEVEL=debug` 可以输出更详细的日志。`/healthz` 会返回当前数据的日期和更新时间
