if (!navigator.language.toLowerCase().startsWith('zh')) {
  document.querySelector('.tip').innerHTML = 'Ranking Updating<br>Just a moment'
}
setTimeout(() => location.reload(), 10000)
