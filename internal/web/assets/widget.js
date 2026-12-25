(() => {
  const carousel = document.querySelector('.carousel')
  const items = [...carousel.querySelectorAll('.list-item')]
  const animations = ['current-to-prev', 'current-to-next', 'next-to-current', 'prev-to-current']
  let current = 0
  let timer = 0
  let touchX = 0

  const wrap = index => (index + items.length) % items.length

  // 按需加载图片
  function load(index) {
    const img = items[wrap(index)].querySelector('img')
    if (!img.hasAttribute('src')) img.src = img.dataset.src
  }

  // 图片加载失败时，改用保底地址再试一次
  function useFallback(img) {
    const { fallback } = img.dataset
    if (!fallback) return
    delete img.dataset.fallback
    if (img.src !== fallback) img.src = fallback
  }

  // step 为 1 时下一张，为 -1 时上一张
  function go(step) {
    if (items.length < 2) return
    const from = items[current]
    const to = items[wrap(current + step)]
    // 快速连点时，立即结束尚未播完的动画
    items.forEach(item => item.classList.remove('current', ...animations))
    from.classList.add(step > 0 ? 'current-to-prev' : 'current-to-next')
    // 立即设置状态、动画只管视觉效果，这样即使动画被浏览器跳过也不会出错
    to.classList.add('current', step > 0 ? 'next-to-current' : 'prev-to-current')
    current = wrap(current + step)
    load(current)
    load(current + step)
  }

  function play() {
    stop()
    timer = setInterval(() => go(1), 5000)
  }
  function stop() {
    clearInterval(timer)
  }

  items.forEach(item => {
    item.addEventListener('animationend', () => item.classList.remove(...animations))
    const img = item.querySelector('img')
    img.addEventListener('error', () => useFallback(img))
    // 首张图可能在脚本运行前就已经加载失败
    if (img.hasAttribute('src') && img.complete && !img.naturalWidth) useFallback(img)
  })

  carousel.querySelector('.prev').addEventListener('click', () => go(-1))
  carousel.querySelector('.next').addEventListener('click', () => go(1))

  // 鼠标移入、页面不可见时暂停
  carousel.addEventListener('pointerenter', stop)
  carousel.addEventListener('pointerleave', play)
  document.addEventListener('visibilitychange', () => document.hidden ? stop() : play())

  // 左右滑动手势
  carousel.addEventListener('touchstart', e => { touchX = e.changedTouches[0].pageX }, { passive: true })
  carousel.addEventListener('touchend', e => {
    const distance = e.changedTouches[0].pageX - touchX
    if (Math.abs(distance) > 50) go(distance > 0 ? -1 : 1)
  })

  load(current - 1)
  load(current + 1)
  play()
})()
