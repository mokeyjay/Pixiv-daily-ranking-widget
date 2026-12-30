<h1 align="center">🖼️ Pixiv Daily Ranking Widget</h1>
<p align="center">
    <a href="README.md">中文</a>
    <br><br>
    Want to add a <b>Pixiv Daily Ranking Widget</b> to your website? It's a matter of one line of code!
    <a href="https://pixiv.mokeyjay.com/demo.html" target="_blank">DEMO</a>
</p>

## ✨ Features
- Easy to use with one line of `HTML` code
- Works on both phones and computers, with swipe support. Adaptive width and height. A minimum size of `240px * 380px` (width \* height) or more is recommended
- Redirect to artwork page by clicking on the widget
- Automatic daily update. Missing images and corrupted data are repaired automatically
- A single executable with nothing else to install, in an image of about 15 MB
- Images can be stored locally or in any S3-compatible object storage, such as Amazon S3 and Cloudflare R2
- Offering an API that includes ranking update date, thumbnail URL and detail page URL etc.

## 🤔 How to use
Just add the below code to your page
```html
<iframe src="https://pixiv.mokeyjay.com" style="width:240px; height:380px; border: 0"></iframe>
```

Taking `WordPress` as an example. On `wp-admin`, click on **Appearance** -> **Widgets**
Then add a **Text** or **Custom HTML** widget as deemed appropriate on the right and fill the code above in

[Advanced Usage](doc/advance-usage.en.md)

## 🛠️ How to deploy
Want to customize the code yourself? Find the service I provide slow? You can easily deploy your own widget!
```shell
docker run -d --name pixiv -p 80:80 -v pixiv-data:/data ghcr.io/mokeyjay/pixiv-daily-ranking-widget
```

[Deployment](doc/deploy.en.md) | [Configuration](doc/config.en.md)

## 🔌 API
`GET /api/ranking`, for example <https://pixiv.mokeyjay.com/api/ranking>. It is CORS-enabled and can be called directly from the front end. Use the `limit` parameter to limit the number of artworks

```json
{
  "date": "2026-12-23",
  "type": "",
  "updated_at": "2026-12-25T09:20:26+08:00",
  "data": [
    {
      "id": 153529523,
      "title": "Title",
      "url": "https://example.com/images/153529523_p0_master1200-afa286f7.jpg",
      "source_url": "https://i.pximg.net/c/480x960/img-master/img/…/153529523_p0_master1200.jpg",
      "artwork_url": "https://www.pixiv.net/artworks/153529523",
      "tags": ["tag"],
      "width": 2893,
      "height": 4093,
      "page_count": 1,
      "rank": 1,
      "yesterday_rank": 6,
      "user_id": 1039353,
      "user_name": "Artist",
      "uploaded_at": 1797865226
    }
  ]
}
```

- `date` is the date of the ranking (could be yesterday or the day before, as the time of refresh on Pixiv is not certain)
- `url` is a thumbnail that can be displayed directly, `source_url` is the original Pixiv address (hotlink protected)
- `yesterday_rank` is `0` if the artwork was not ranked yesterday
- Returns `503` on first startup until the data is ready

> The old endpoints `?r=api/pixiv-json` and `?r=api/source-json` still work and return the same format. Please use `/api/ranking` for new integrations

## 🆙 Upgrading Guide
### Upgrading from 6.x to 7.0
7.0 is a complete rewrite in Go and is **not compatible with the configuration file and data directory of older versions**. Please [deploy](doc/deploy.en.md) it from scratch. The `iframe` code and the API are unaffected

| 6.x | 7.0 |
|---|---|
| `config.php` | [Environment variables](doc/config.en.md) |
| `/var/www/html/storage` | `/data` |
| `php index.php -j=refresh` | `/pixiv-widget refresh` (usually not needed) |
| `php index.php -j=clear-log`, log files | Logs go to standard error, use `docker logs` |
| `DISABLE_WEB_JOB` | Removed. Updates are scheduled internally |
| `IMAGE_HOSTING_EXTEND_*` | Removed, the corresponding image hosts are no longer supported |

## 🌟 Changelog
### 7.0
#### New Features
- Completely rewritten in Go. PHP, Nginx and crontab are no longer needed, and it uses only 10-odd MB of memory when idle
- Self-healing: missing images are refetched, corrupted data is rebuilt, interrupted updates are resumed, and failures are retried with exponential backoff
- A single image failing to download or upload no longer fails the whole update
- Image hosts that keep failing are skipped automatically, and the front end switches to a fallback address when an image fails to load
- Object storage as an image host, supporting any S3-compatible service
- New API endpoint `/api/ranking`. The old ones still work
- Health check endpoint `/healthz`
- `PIXIV_PHPSESSID` option to show login-only artworks
- Mobile-first front end: swiping follows your finger and loops endlessly, the rank, title and author appear on touch, and several artworks are shown side by side when there is enough horizontal space
- Copy the embed code from the demo page with one click
#### Optimizations
- Images are downloaded concurrently. The first startup usually takes only a few seconds
- Artworks that stay on the ranking are no longer downloaded and uploaded again
- `URL` is no longer required
- Autoplay stops while the widget is off screen, saving data and battery
- The image runs as a non-root user and contains no shell
#### Fixes
- The `color` URL parameter could be used to inject arbitrary code
- HTTPS certificates of Pixiv and image hosts were not verified
- Internal files such as logs could be accessed directly
- Updates could run more than once under high concurrency
#### Other
- Removed updating on visits. It was meant for shared hosting without cron, and updates are now scheduled internally
- Removed image hosts that no longer work: 58, chkaja, catbox and tietuku. Also removed riyugo and sm.ms

[History](doc/log.en.md)

## 👨‍💻 About author
[mokeyjay](https://www.mokeyjay.com), IT and ACG lover
