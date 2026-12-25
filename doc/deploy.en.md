# Deployment
> If Pixiv is not directly accessible from your server, set `PROXY`

## Docker
```shell
docker run -d --name pixiv --restart unless-stopped -p 80:80 -v pixiv-data:/data ghcr.io/mokeyjay/pixiv-daily-ranking-widget
```
Or use [compose.yaml](../compose.yaml)

Then visit `http://localhost/demo.html`. The first startup takes a few seconds to a few minutes to fetch the data, during which "Ranking Updating" is displayed

[All configuration options](config.en.md)

### Mounting a host directory
The container runs as uid `65532`. To mount a host directory instead of a volume, make it writable first
```shell
mkdir -p ./pixiv-data && sudo chown 65532:65532 ./pixiv-data
```

### Multiple containers
Multiple containers on the same machine can share the same `/data`. Only one of them performs the update, the others pick up the new data automatically

## Build from source
Requires [Go](https://go.dev/dl/) 1.27 or later
```shell
git clone https://github.com/mokeyjay/Pixiv-daily-ranking-widget.git
cd Pixiv-daily-ranking-widget
go build ./cmd/pixiv-widget
URL=https://example.com/ ./pixiv-widget
```
It listens on port `8080` by default and stores data in `data` under the current directory

## Reverse proxy
The program does not serve HTTPS itself, use a reverse proxy such as Nginx or Caddy. For example, to deploy under the sub-path `/pixiv/` with Nginx, set `URL=https://example.com/pixiv/`
```nginx
location /pixiv/ {
    proxy_pass http://127.0.0.1:8080/;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

## How updates work
The program checks on startup and every 30 minutes, and does the following automatically:
- Fetches a new ranking once it is published. The old data is only replaced after everything is ready
- Refetches missing images
- Retries after failures, starting at 1 minute and gradually backing off to about 1 hour. The old data is displayed in the meantime

To check immediately
```shell
docker exec pixiv /pixiv-widget refresh
```

## Troubleshooting
```shell
docker logs pixiv
```
Set `LOG_LEVEL=debug` for more detailed logs. `/healthz` returns the date and update time of the current data
