(() => {
  const INTERVAL = 5000
  const CLONES = 30
  const widget = document.querySelector('.widget')
  const list = widget.querySelector('.slides')
  const originals = [...list.children]
  const count = originals.length
  const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)')
  const paused = new Set()
  let playTimer = 0
  let settleTimer = 0
  let infoTimer = 0

  if (!navigator.language.toLowerCase().startsWith('zh')) {
    widget.querySelector('.prev').ariaLabel = 'Previous'
    widget.querySelector('.next').ariaLabel = 'Next'
  }

  // 首尾各补上一些副本，使第一张的左边是最后一张、最后一张的右边是第一张。
  // 滚动到副本上并停稳后，再瞬间换到对应的原件上，因此可以一直滑下去
  const mod = i => ((i % count) + count) % count
  const clone = i => {
    const slide = originals[mod(i)].cloneNode(true)
    slide.ariaHidden = 'true'
    slide.classList.add('clone')
    slide.querySelector('a').tabIndex = -1
    return slide
  }
  const range = Array.from({ length: CLONES }, (_, i) => i)
  list.prepend(...range.map(i => clone(i - CLONES)))
  list.append(...range.map(i => clone(i)))
  const slides = [...list.children]
  const home = i => CLONES + mod(i - CLONES) // 任意位置对应的原件位置
  let target = CLONES

  // 图片加载失败时，改用保底地址再试一次
  function useFallback(img) {
    const { fallback } = img.dataset
    if (!fallback) return
    delete img.dataset.fallback
    if (img.src !== fallback) img.src = fallback
  }
  const images = slides.map(slide => slide.querySelector('img'))
  images.forEach(img => {
    img.addEventListener('error', () => useFallback(img))
    // 首张图可能在脚本运行前就已经加载失败
    if (img.hasAttribute('src') && img.complete && !img.naturalWidth) useFallback(img)
  })

  // 所有作品都能同时放下时，无需滚动
  const fits = () => widget.classList.contains('single')
  const jump = left => list.scrollTo({ left, behavior: 'instant' })

  // 尺寸改变（例如旋转屏幕）后，停留在原来的作品上
  function layout() {
    const last = originals[count - 1]
    const width = last.offsetLeft + last.offsetWidth - originals[0].offsetLeft
    widget.classList.toggle('single', width <= list.clientWidth + 1)
    jump(slides[target].offsetLeft)
    schedule()
  }

  // 滚动停稳后，记录当前位置，并从副本换到原件
  function settle() {
    if (paused.has('touch') || fits()) return
    const distance = slide => Math.abs(slide.offsetLeft - list.scrollLeft)
    const nearest = slides.reduce((best, slide, i) => distance(slide) < distance(slides[best]) ? i : best, 0)
    target = home(nearest)
    if (target !== nearest) jump(slides[target].offsetLeft)
    schedule()
  }
  function settleSoon() {
    clearTimeout(settleTimer)
    settleTimer = setTimeout(settle, 150)
  }

  // step 为 1 时下一张，为 -1 时上一张
  function go(step) {
    if (fits()) return
    const next = home(target + step)
    // 即将越过首尾时，先换到另一端的相同画面上，再继续滚动
    if (next !== target + step) jump(list.scrollLeft + slides[next - step].offsetLeft - slides[target].offsetLeft)
    target = next
    list.scrollTo({ left: slides[target].offsetLeft, behavior: reducedMotion.matches ? 'instant' : 'smooth' })
    schedule()
  }

  // 自动播放。只要有任何一个暂停的理由就不播放
  function schedule() {
    clearTimeout(playTimer)
    if (paused.size || reducedMotion.matches || fits()) return
    playTimer = setTimeout(() => go(1), INTERVAL)
  }
  function pause(reason, on) {
    paused[on ? 'add' : 'delete'](reason)
    schedule()
  }

  list.addEventListener('scroll', settleSoon, { passive: true })
  widget.querySelector('.prev').addEventListener('click', () => go(-1))
  widget.querySelector('.next').addEventListener('click', () => go(1))
  document.addEventListener('keydown', e => {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
    const step = { ArrowLeft: -1, ArrowRight: 1 }[e.key]
    if (!step) return
    e.preventDefault()
    go(step)
  })

  // 鼠标移入、手指按住、键盘操作时暂停
  widget.addEventListener('pointerenter', e => e.pointerType === 'mouse' && pause('hover', true))
  widget.addEventListener('pointerleave', () => pause('hover', false))
  widget.addEventListener('focusin', e => pause('focus', e.target.matches(':focus-visible')))
  widget.addEventListener('focusout', () => pause('focus', false))
  // 触屏没有悬停，因此在手指触碰时显示作品信息，松开片刻后隐藏
  widget.addEventListener('touchstart', () => {
    pause('touch', true)
    clearTimeout(infoTimer)
    widget.classList.add('touched')
  }, { passive: true })
  for (const type of ['touchend', 'touchcancel']) {
    widget.addEventListener(type, e => {
      if (e.touches.length) return
      pause('touch', false)
      settleSoon()
      infoTimer = setTimeout(() => widget.classList.remove('touched'), 2000)
    })
  }

  // 页面不可见，或者挂件被滚动到屏幕外时暂停，节省流量和电量
  document.addEventListener('visibilitychange', () => pause('hidden', document.hidden))
  new IntersectionObserver(([entry]) => pause('offscreen', !entry.isIntersecting)).observe(widget)
  reducedMotion.addEventListener('change', schedule)
  pause('hidden', document.hidden)

  layout()
  new ResizeObserver(layout).observe(list)

  // 提前一屏加载图片。副本和原件一起加载，互换时才不会闪烁
  const loader = new IntersectionObserver(entries => entries.forEach(({ isIntersecting, target: slide }) => {
    if (!isIntersecting) return
    const index = mod(slides.indexOf(slide) - CLONES)
    slides.forEach((other, i) => {
      if (mod(i - CLONES) !== index) return
      loader.unobserve(other)
      if (!images[i].hasAttribute('src')) images[i].src = images[i].dataset.src
    })
  }), { root: list, rootMargin: '0px 100%' })
  slides.forEach(slide => loader.observe(slide))

  // 看不见的作品不参与 Tab 键切换
  const focusable = new IntersectionObserver(entries => entries.forEach(({ isIntersecting, target: slide }) => {
    slide.querySelector('a').tabIndex = isIntersecting ? 0 : -1
  }), { root: list, threshold: 0.5 })
  originals.forEach(slide => focusable.observe(slide))
})()
