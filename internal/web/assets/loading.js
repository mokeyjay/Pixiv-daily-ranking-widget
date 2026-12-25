if (!navigator.language.toLowerCase().startsWith('zh')) {
  document.documentElement.lang = 'en'
  document.querySelector('.tip').textContent = 'Ranking Updating, just a moment'
}
setTimeout(() => location.reload(), 10000)
