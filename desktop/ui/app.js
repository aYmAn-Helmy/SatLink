'use strict'
const $ = (id) => document.getElementById(id),
  v = $('video')
const icon = (name) =>
  '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
  (icons[name] || '') +
  '</svg>'
function setIcon(id, name) {
  $(id).innerHTML = icon(name)
}
document.querySelectorAll('[data-i]').forEach((el) => {
  el.innerHTML = icon(el.dataset.i)
  if (el.title) el.setAttribute('aria-label', el.title)
})
let prefs = {},
  gen = 0,
  online = false,
  busy = false,
  scanning = false,
  scanN = 0,
  channels = [],
  byId = new Map(),
  visible = [],
  tab = 'all',
  id = '',
  pending = '',
  follow = false,
  followPause = 0,
  save = false,
  high = false,
  signal = null,
  events = [],
  selectedTrack = 0,
  tracks = [],
  requestNo = 0,
  playingTicket = '',
  controller,
  objectURL = '',
  view = 'home',
  stopped = true,
  paused = false,
  localFile = false,
  lastSeen = '',
  lastSuccess = 0
let failureCount = 0,
  scanError = '',
  toastTimer,
  idleTimer,
  watchdog,
  retrying = 0,
  playHead = 0,
  abortConnect,
  connectSerial = 0,
  mutedByBrowser = false
const wait = (t) => new Promise((r) => setTimeout(r, t))
async function api(action, fields = {}, abortSignal) {
  let r
  try {
    r = await fetch('api', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-UT4B': 'desktop' },
      body: JSON.stringify({ action, gen, ...fields }),
      signal: abortSignal,
    })
  } catch (e) {
    if (e.name === 'AbortError') throw e
    throw new Error('تعذّر الوصول للبرنامج. أعد فتح SatLink Desktop.')
  }
  if (!r.ok) throw new Error('تعذّر إتمام الطلب. أعد فتح البرنامج.')
  const result = await r.json()
  if (result.error) throw new Error(result.error)
  return result
}
function toast(s) {
  clearTimeout(toastTimer)
  let el = $(document.fullscreenElement ? 'slate' : 'toast')
  el.textContent = s
  el.hidden = false
  toastTimer = setTimeout(() => {
    $('toast').hidden = $('slate').hidden = true
  }, 4200)
}
function popup(title, html) {
  $('dialogTitle').textContent = title
  $('body').innerHTML = html
  if (!$('modal').open) $('modal').showModal()
}
function closeModal() {
  $('modal').close()
}
$('hide').onclick = closeModal
$('modal').onclick = (e) => {
  if (e.target === $('modal')) {
    const r = e.target.getBoundingClientRect()
    if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) closeModal()
  }
}
function plain(tag, cls, s) {
  let n = document.createElement(tag)
  n.className = cls || ''
  if (s != null) n.textContent = s
  return n
}
function choice(label, ic, fn, active = false) {
  let b = plain('button', 'choice' + (active ? ' active' : ''))
  b.innerHTML = icon(ic)
  b.append(plain('span', '', label))
  b.onclick = fn
  $('body').append(b)
}
function infoRow(name, val) {
  let el = plain('div', 'infoRow')
  el.append(plain('span', '', name), plain('b', '', val))
  $('body').append(el)
}
function toggle(name, hint, checked, fn) {
  let el = plain('label', 'opt'),
    text = plain('div', '', name),
    cb = plain('input')
  text.append(plain('small', '', hint))
  cb.type = 'checkbox'
  cb.checked = checked
  el.append(text, cb)
  $('body').append(el)
  cb.onchange = async () => {
    cb.disabled = true
    try {
      await fn(cb.checked)
    } catch (e) {
      cb.checked = !cb.checked
      closeModal()
      toast(e.message)
    } finally {
      cb.disabled = false
    }
  }
}
function help() {
  popup(
    'الاتصال والاختصارات',
    '<p>افتح إعدادات الشبكة على الرسيفر وابحث عن عنوان IPv4 في معلومات الاتصال، أو راجع قائمة الأجهزة المتصلة بالراوتر. اكتب عنوان الرسيفر نفسه في خانة الاتصال.</p><p>ينفع توصّل الرسيفر بكابل والكمبيوتر بالواي فاي على نفس الراوتر. إذا تعذّر البث، أغلق تطبيق الموبايل وجرّب قناة فضائية مجانية.</p>',
  )
  for (let [a, b] of [
    ['بحث', '/'],
    ['القناة التالية أو السابقة', '↑   ↓'],
    ['تشغيل أو إيقاف مؤقت', 'Space'],
    ['كتم الصوت', 'M'],
    ['ملء الشاشة', 'F'],
    ['قائمة القنوات', 'L'],
  ])
    infoRow(a, b)
}
$('ipHelp').onclick = $('help').onclick = help
let remoteControl = false, direct = true, compatible = false
function settings() {
  popup('الإعدادات', '')
  toggle(
    'متابعة ريموت الجهاز',
    'عند تغيير القناة بالريموت يتبعها الكمبيوتر تلقائيًا.',
    follow,
    async (on) => {
      await api('follow', { on })
      follow = on
      followPause = 0
    },
  )
  toggle(
    'حفظ روابط البث',
    'إعادة استخدام رابط القناة على هذا الكمبيوتر. إيقاف الخيار يمسح الروابط المحفوظة.',
    save,
    async (on) => {
      await api('save', { on })
      save = on
    },
  )
  toggle('التحكم في قناة التلفزيون', 'عند اختيار قناة يدويًا تتغير على التلفزيون أيضًا. يُغلق عند إعادة تشغيل البرنامج.', remoteControl, async on => { remoteControl = on })
  toggle('وضع التوافق', 'فعّله عند ظهور تشوّش أو تقطيع. يعيد ترميز الفيديو على الكمبيوتر لهذه الجلسة.', compatible, async on => {
    compatible = on
    if (online && id && !localFile && !stopped) start(id, false, true, selectedTrack)
  })
  if (online)
    toggle('الجودة العالية', 'يرسل أمر تغيير الجودة للرسيفر ويعيد فتح البث.', high, async (on) => {
      await api('quality', { on })
      high = on
      closeModal()
      if (id && !stopped && !localFile) start(id, false, true, selectedTrack)
    })
  if (online && !localFile) choice('إشارة الاستقبال', 'Signal', signalPanel)
  if (online)
    choice('تحديث قائمة القنوات', 'RefreshCw', () => {
      closeModal()
      syncChannels()
    })
  if (online) choice('تغيير الرسيفر أو قطع الاتصال', 'Unplug', disconnect)
  choice('فتح فيديو أو صوت من الكمبيوتر', 'FolderOpen', loadFile)
  choice('المساعدة والاختصارات', 'Keyboard', help)
}
$('settings').onclick = settings
$('status').onclick = () => {
  if (online) settings()
}
function setOffline(note = '') {
  online = false
  scanning = false
  scanN++
  busy = false
  view = 'home'
  high = false
  localFile = false
  stopped = true
  id = ''
  lastSeen = ''
  pending = ''
  signal = null
  events = []
  gen = 0
  failureCount = 0
  clearVideo()
  channels = []
  byId.clear()
  $('watch').hidden = true
  $('landing').hidden = false
  $('status').classList.remove('online')
  $('statusText').textContent = 'غير متصل'
  $('status').disabled = true
  $('ipTag').textContent = ''
  $('search').value = ''
  tab = 'all'
  $('sat').innerHTML = '<option value="">كل الأقمار</option>'
  $('sync').classList.remove('spin')
  $('sync').disabled = false
  document.title = 'SatLink Desktop'
  showMessage(note)
}
async function disconnect() {
  closeModal()
  ++connectSerial
  abortConnect?.abort()
  setOffline()
  await api('disconnect').catch(() => {})
}
function showMessage(t = '', working = false) {
  $('connMessage').textContent = t
  $('connMessage').classList.toggle('busy', working)
  $('connMessage').hidden = !t
  $('go').disabled = $('ip').disabled = working
  $('discover').querySelector('span').textContent = working ? 'إلغاء' : 'بحث تلقائي عن الرسيفر'
  $('discover').querySelector('i').innerHTML = icon(working ? 'LoaderCircle' : 'ScanLine')
  $('discover').querySelector('i').classList.toggle('spin', working)
}
function connected(ok) {
  $('status').classList.toggle('online', ok)
  $('statusText').textContent = ok ? 'متصل' : 'إعادة الاتصال…'
  $('status').disabled = false
}
function fillPrefs(s) {
  prefs = s
  follow = s.follow
  save = s.save
  gen = s.gen
  v.volume = s.volume ?? 0.75
  $('volume').value = Math.round(v.volume * 100)
  muteIcon()
}
async function connect(auto) {
  if (busy) {
    ++connectSerial
    abortConnect?.abort()
    busy = false
    showMessage()
    api('disconnect').catch(() => {})
    return
  }
  busy = true
  const startJob = ++connectSerial
  abortConnect = new AbortController()
  showMessage(auto ? 'جارٍ البحث على الشبكة المحلية…' : 'جارٍ الاتصال بالرسيفر…', true)
  try {
    const s = await api(auto ? 'discover' : 'connect', { ip: $('ip').value.trim() }, abortConnect.signal)
    if (startJob !== connectSerial) return
    fillPrefs(s)
    online = true
    stopped = false
    connected(true)
    lastSeen = s.id || ''
    view = 'tv'
    $('ipTag').textContent = s.ip
    $('ip').value = s.ip
    $('watch').hidden = false
    $('landing').hidden = true
    $('library').hidden = false
    $('watch').classList.remove('wide')
    $('sync').disabled = false
    showMessage()
    setChannels(s.channels || [])
    clearGuide()
    setSignal(null)
    setDetails()
    curtain('اختر قناة لبدء المشاهدة', '', 'MonitorPlay')
    if (lastSeen) start(lastSeen)
    if (!channels.length) syncChannels()
    else $('scanInfo').hidden = true
  } catch (e) {
    if (startJob === connectSerial && e.name !== 'AbortError') setOffline(e.message)
  } finally {
    if (startJob === connectSerial) busy = false
  }
}
$('discover').onclick = () => connect(true)
$('ipForm').onsubmit = (e) => {
  e.preventDefault()
  connect(false)
}
async function syncChannels() {
  if (!online || scanning) return
  scanning = true
  const task = ++scanN
  let first = true,
    had = channels.length > 0
  const valid = () => task === scanN && online
  $('scanInfo').hidden = false
  $('scanInfo').textContent = 'جارٍ تحميل القنوات من الرسيفر…'
  $('sync').disabled = true
  $('sync').classList.add('spin')
  try {
    while (valid()) {
      if (pending) {
        await wait(200)
        continue
      }
      let data = await api(first ? 'scan' : 'more')
      if (!valid()) return
      first = false
      if (data.done) {
        setChannels(data.channels || [])
        if (data.incomplete) toast('توقف التحديث قبل نهايته. تم الاحتفاظ بالقنوات السابقة.')
        break
      }
      if (!had && data.channels?.length) setChannels(channels.concat(data.channels))
      $('scanInfo').textContent = 'تحديث القائمة · ' + data.total + ' قناة'
      await wait(60)
    }
  } catch (e) {
    if (valid()) toast(e.message)
  } finally {
    if (valid()) {
      scanning = false
      $('sync').disabled = false
      $('sync').classList.remove('spin')
      $('scanInfo').hidden = true
      render()
      setDetails()
    }
  }
}
$('sync').onclick = syncChannels
function setChannels(rows) {
  channels = rows
  byId = new Map(rows.map((c) => [c.id, c]))
  const value = $('sat').value
  const sats = Array.from(new Set(rows.map((c) => c.sat).filter(Boolean)))
  $('sat').innerHTML = '<option value="">كل الأقمار</option>'
  for (const s of sats) $('sat').add(new Option(s, s))
  if (sats.includes(value)) $('sat').value = value
  render()
  setDetails()
}
function logo(el, c) {
  if (c?.logo && /^\d+_\d+_\d+\.webp$/.test(c.logo)) {
    const img = new Image()
    img.alt = ''
    img.loading = 'lazy'
    img.src = 'logos/' + c.logo
    img.onerror = () => {
      el.innerHTML = icon('TvMinimal')
    }
    el.replaceChildren(img)
  } else el.innerHTML = icon(c?.radio ? 'Radio' : 'TvMinimal')
}
function norm(s) {
  return (s || '')
    .toLowerCase()
    .replace(/[أإآ]/g, 'ا')
    .replace(/[ًٌٍَُِّْـ\s]/g, '')
    .replace(/[٠-٩]/g, (c) => String(c.charCodeAt(0) - 1632))
}
let drawn = 0
function render(reset = false) {
  const q = norm($('search').value),
    sat = $('sat').value
  visible = channels.filter(
    (c) =>
      (tab === 'all' || (tab === 'radio' ? c.radio : prefs.favorites[c.id])) &&
      (!sat || sat === c.sat) &&
      (!q || norm(c.name).includes(q) || String(c.n).includes(q) || String(c.freq || '').includes(q)),
  )
  document
    .querySelectorAll('[data-tab]')
    .forEach((b) => b.classList.toggle('selected', b.dataset.tab === tab))
  $('count').textContent = visible.length
  let pos = reset ? 0 : $('rows').scrollTop
  $('rows').replaceChildren()
  drawn = 0
  if (!visible.length)
    $('rows').append(
      plain(
        'div',
        'empty',
        scanning
          ? 'جارٍ جلب القائمة…'
          : tab === 'fav'
            ? 'اضغط على القلب لإضافة قناة للمفضلة.'
            : channels.length
              ? 'لا توجد قنوات مطابقة.'
              : 'اضغط على زر التحديث لتحميل القنوات.',
      ),
    )
  else appendRows(Math.max(70, Math.ceil(pos / 63) + 40))
  $('rows').scrollTop = pos
}
function appendRows(count = 70) {
  let frag = document.createDocumentFragment(),
    end = Math.min(visible.length, drawn + count)
  for (; drawn < end; drawn++) {
    let c = visible[drawn],
      el = plain('div', 'row' + (c.id === id && !localFile ? ' active' : '')),
      b = plain('button', 'item'),
      l = plain('span', 'logo'),
      txt = plain('span', 'chtext'),
      name = plain('span', 'tname', c.name)
    el.dataset.id = c.id
    b.title = c.name
    name.dir = 'auto'
    logo(l, c)
    let sub = [c.radio ? 'راديو' : c.hd ? 'HD' : '', c.sat, c.freq ? c.freq + ' ' + (c.pol || '') : '']
      .filter(Boolean)
      .join(' · ')
    txt.append(name)
    if (sub) {
      const subEl = plain('small', '', sub)
      subEl.dir = 'auto'
      txt.append(subEl)
    }
    b.append(plain('span', 'chno', c.n), l, txt)
    b.onclick = () => start(c.id, true)
    let fav = plain('button', 'icon fav' + (prefs.favorites[c.id] ? ' chosen' : ''))
    fav.title = 'تبديل المفضلة'
    fav.setAttribute('aria-label', fav.title)
    fav.innerHTML = icon('Heart')
    fav.onclick = () => favorite(c.id)
    el.append(b, fav)
    frag.append(el)
  }
  $('rows').append(frag)
}
$('rows').onscroll = () => {
  const el = $('rows')
  if (el.scrollTop + el.clientHeight > el.scrollHeight - 350 && drawn < visible.length) appendRows()
}
$('search').oninput = $('sat').onchange = () => render(true)
document.querySelectorAll('[data-tab]').forEach(
  (btn) =>
    (btn.onclick = () => {
      tab = btn.dataset.tab
      render(true)
    }),
)
async function favorite(sid) {
  if (!sid || (localFile && !online)) return
  const next = !prefs.favorites[sid]
  try {
    await api('favorite', { id: sid, on: next })
    prefs.favorites[sid] = next
    if (tab === 'fav') render()
    else document.querySelector('[data-id="' + sid + '"] .fav')?.classList.toggle('chosen', next)
    if (sid === id) $('like').classList.toggle('chosen', next)
  } catch (e) {
    toast(e.message)
  }
}
$('like').onclick = () => favorite(id)
function setDetails() {
  if (localFile) return
  let c = byId.get(id)
  $('title').textContent = c?.name || (id ? 'القناة الحالية' : 'اختر قناة')
  document.title = (id ? $('title').textContent + ' · ' : '') + 'SatLink Desktop'
  $('like').disabled = !id
  $('like').classList.toggle('chosen', !!prefs.favorites?.[id])
  logo($('nowLogo'), c)
  const freq = c?.freq || signal?.freq,
    pol = c?.pol || signal?.pol,
    sr = c?.sr || signal?.sr
  $('freq').textContent =
    [c?.sat || signal?.sat, freq ? freq + ' ' + (pol || '') : '', sr, c?.radio ? 'راديو' : c?.hd ? 'HD' : '']
      .filter(Boolean)
      .join('  ·  ') || (id ? 'Senator Black AI' : '')
}
function setSignal(s) {
  signal = s
  for (const [el, bar, key] of [
    ['str', 'barS', 'strength'],
    ['qua', 'barQ', 'quality'],
  ]) {
    const x = s?.[key] ?? -1
    $(el).textContent = x < 0 ? '—' : x + '%'
    $(bar).style.width = Math.max(0, x) + '%'
  }
  setDetails()
}
async function pollSignal() {
  let stamp = gen,
    hold = id
  if (!online || pending || localFile) return
  try {
    const s = await api('signal')
    if (stamp === gen && id === hold) setSignal(s.value)
  } catch {
    if (stamp === gen) setSignal(null)
  }
}
let tuning = false
async function signalPanel() {
  if (!online || localFile) return
  popup('إشارة الاستقبال', '<div id="sigDetails"></div>')
  paintSignal()
  choice('تحديث القياسات', 'RefreshCw', async () => {
    await pollSignal()
    paintSignal()
  })
  choice('ضبط تردد يدوي', 'SlidersHorizontal', frequencyForm)
  if (stopped && id)
    choice('العودة للقناة', 'Play', () => {
      closeModal()
      start(id, false, true)
    })
  await pollSignal()
  paintSignal()
}
function paintSignal() {
  const box = $('sigDetails')
  if (!box || !$('modal').open) return
  box.replaceChildren()
  const c = byId.get(id)
  for (const [k, n] of [
    ['قوة الإشارة', 'strength'],
    ['جودة الإشارة', 'quality'],
  ]) {
    const val = signal?.[n] ?? -1
    let wrap = plain('div', 'sigGauge'),
      track = plain('div', 'track'),
      bar = plain('div', n)
    wrap.append(plain('span', '', k), plain('b', '', val >= 0 ? val + '%' : '—'))
    bar.style.width = Math.max(0, val) + '%'
    track.append(bar)
    box.append(wrap, track)
  }
  for (const [k, value] of [
    ['القمر', signal?.sat || (!stopped && c?.sat)],
    ['التردد', signal?.freq || (!stopped && c?.freq)],
    ['الاستقطاب', signal?.pol || (!stopped && c?.pol)],
    ['معدل الترميز', signal?.sr || (!stopped && c?.sr)],
  ]) {
    const row = plain('div', 'infoRow')
    row.append(plain('span', '', k), plain('b', '', value || '—'))
    box.append(row)
  }
}
$('meter').onclick = signalPanel
setInterval(async () => {
  if (!tuning && $('modal').open && $('sigDetails') && !scanning) {
    await pollSignal()
    paintSignal()
  }
}, 2100)
function frequencyForm() {
  const c = byId.get(id)
  popup(
    'ضبط التردد',
    '<p>تطبيق التردد يوقف البث ويغيّر ضبط الرسيفر. الإعدادات هنا لعدسة Universal بدون مفتاح DiSEqC. اتركها دون تغيير إذا كان تركيبك مختلفًا.</p>' +
      '<form id="freqForm"><label>التردد بالميجاهرتز<input id="hz" type="number" min="3000" max="13000" required></label><label>معدل الترميز<input id="sr" type="number" min="100" max="65000" required></label>' +
      '<label>موقع القمر بالدرجات<input id="orbit" type="number" min="0" max="180" step="0.1" required value="7"></label><label>الاتجاه<select id="way"><option value="w">غرب</option><option value="e">شرق</option></select></label>' +
      '<label>الاستقطاب<select id="polar"><option value="H">أفقي H</option><option value="V">رأسي V</option></select></label><button class="primary">تطبيق التردد</button></form><p id="tuneMessage"></p>',
  )
  $('hz').value = signal?.freq || c?.freq || ''
  $('sr').value = signal?.sr || c?.sr || 27500
  $('polar').value = signal?.pol || c?.pol || 'H'
  const orbit = (signal?.sat || c?.sat || '').match(/([0-9]+(?:[.][0-9]+)?)\s*°?\s*([we])/i)
  if (orbit) {
    $('orbit').value = Number(orbit[1])
    $('way').value = orbit[2].toLowerCase()
  }
  $('freqForm').onsubmit = async (e) => {
    e.preventDefault()
    if (tuning) return
    const data = {
      freq: Number($('hz').value),
      rate: Number($('sr').value),
      angle: Math.round(Number($('orbit').value) * 10),
      west: $('way').value === 'w',
      pol: $('polar').value,
    }
    stopped = true
    pending = ''
    tuning = true
    clearVideo()
    setIcon('play', 'Play')
    clearGuide()
    curtain('وضع قياس الإشارة', 'اختر قناة أو اضغط تشغيل للعودة للمشاهدة.', 'SatelliteDish')
    $('tuneMessage').textContent = 'جارٍ ضبط التردد…'
    try {
      let a = await api('frequency', data)
      setSignal(a.value)
      if ($('modal').open && $('freqForm')) signalPanel()
    } catch (err) {
      if ($('tuneMessage')) $('tuneMessage').textContent = err.message
      else toast(err.message)
    } finally {
      tuning = false
    }
  }
}
function clearGuide() {
  events = []
  $('now').textContent = 'دليل البرامج غير متاح'
  $('later').textContent = '—'
  $('nowTime').textContent = $('laterTime').textContent = ''
  $('progress').style.width = '0'
}
async function guide() {
  let hold = id
  if (!online || !hold || localFile || pending) return
  try {
    let g = await api('epg', { id: hold })
    if (id !== hold || localFile) return
    clearGuide()
    events = g.items || []
    const now = events.find((x) => x.now),
      later = events.find((x) => !x.now)
    if (now) {
      $('now').textContent = now.title
      $('nowTime').textContent = now.start + ' – ' + now.end
      $('progress').style.width = now.progress + '%'
    }
    if (later) {
      $('later').textContent = later.title
      $('laterTime').textContent = later.start + ' – ' + later.end
    }
  } catch {}
}
$('epg').onclick = () => {
  popup(
    'دليل البرامج',
    events.length ? '' : '<p>لا توجد بيانات برامج متاحة من الرسيفر لهذه القناة حاليًا.</p>',
  )
  for (let e of events) infoRow(e.title, e.start + ' – ' + e.end)
  if (online)
    choice('تحديث الدليل', 'RefreshCw', async () => {
      await guide()
      $('epg').click()
    })
}
function curtain(title, desc = '', ic = 'LoaderCircle', retry = false) {
  const c = $('curtain')
  c.hidden = !title
  $('flag').hidden = !!title || localFile || paused
  c.firstElementChild.innerHTML = icon(ic)
  c.firstElementChild.classList.toggle('spin', ic === 'LoaderCircle')
  $('videoTitle').textContent = title
  $('videoDesc').textContent = desc
  $('retry').hidden = !retry
  if (title) $('screen').classList.remove('idle')
}
function clearVideo() {
  ++requestNo
  clearTimeout(watchdog)
  controller?.abort()
  controller = null
  playingTicket = ''
  v.onerror = v.onplaying = v.onended = null
  v.pause()
  v.removeAttribute('src')
  v.load()
  if (objectURL) URL.revokeObjectURL(objectURL)
  objectURL = ''
  tracks = []
  selectedTrack = 0
  mutedByBrowser = false
  paused = false
  playHead = 0
  lastSuccess = 0
}
async function resume() {
  try {
    await v.play()
  } catch (e) {
    if (e.name !== 'NotAllowedError') return
    v.muted = true
    mutedByBrowser = true
    muteIcon()
    try {
      await v.play()
      toast('اضغط على زر الصوت لسماع القناة')
    } catch {
      curtain('اضغط تشغيل لبدء المشاهدة', '', 'Play')
    }
  }
}
const syncToLive = () => {
  try {
    let b = v.buffered
    if (b.length && b.end(b.length - 1) - v.currentTime > 5)
      v.currentTime = Math.max(0, b.end(b.length - 1) - 1.4)
  } catch {}
}
function mediaType(data) {
  const find = (s) => {
    for (let i = 0; i < data.length - 6; i++)
      if (
        data[i] === s.charCodeAt(0) &&
        data[i + 1] === s.charCodeAt(1) &&
        data[i + 2] === s.charCodeAt(2) &&
        data[i + 3] === s.charCodeAt(3)
      )
        return i
    return -1
  }
  const p = find('avcC'),
    audio = find('mp4a') >= 0
  const codec = []
  if (p >= 0)
    codec.push('avc1.' + [...data.slice(p + 5, p + 8)].map((n) => n.toString(16).padStart(2, '0')).join(''))
  if (audio) codec.push('mp4a.40.2')
  return (p >= 0 ? 'video' : 'audio') + '/mp4; codecs="' + codec.join(',') + '"'
}
function waitEvent(el, name, sig) {
  return new Promise((resolve, reject) => {
    const finish = () => {
        cleanup()
        resolve()
      },
      bad = () => {
        cleanup()
        reject(new Error('تعذّرت قراءة البث.'))
      }
    function cleanup() {
      el.removeEventListener(name, finish)
      el.removeEventListener('error', bad)
      sig.removeEventListener('abort', bad)
    }
    el.addEventListener(name, finish)
    el.addEventListener('error', bad)
    sig.addEventListener('abort', bad)
    if (sig.aborted) bad()
  })
}
async function attach(ticket, n, sig) {
  const path = 'live/' + ticket
  if (!window.MediaSource) {
    v.src = path
    resume()
    return
  }
  const stream = new MediaSource()
  objectURL = URL.createObjectURL(stream)
  let opened = waitEvent(stream, 'sourceopen', sig)
  v.src = objectURL
  await opened
  const reply = await fetch(path, { signal: sig, cache: 'no-store' })
  if (!reply.ok) throw new Error('تعذّر فتح رابط البث من الرسيفر.')
  const reader = reply.body.getReader()
  let init = new Uint8Array(0),
    sb,
    appended = false
  for (;;) {
    const chunk = await reader.read()
    if (n !== requestNo || sig.aborted) return
    if (chunk.done) {
      if (stream.readyState === 'open') stream.endOfStream()
      throw new Error('توقف وصول البث من الرسيفر.')
    }
    let data = chunk.value
    if (!sb) {
      const merged = new Uint8Array(init.length + data.length)
      merged.set(init)
      merged.set(data, init.length)
      init = merged
      let offset = 0,
        moov = false
      const view = new DataView(init.buffer)
      while (offset + 8 <= init.length) {
        const size = view.getUint32(offset)
        if (size < 8 || offset + size > init.length) break
        if (view.getUint32(offset + 4) === 0x6d6f6f76) {
          moov = true
          break
        }
        offset += size
      }
      if (!moov) {
        if (init.length > 1024 * 1024) throw new Error('تعذّرت قراءة وصف الفيديو.')
        continue
      }
      const mime = mediaType(init)
      if (direct && mime.startsWith('audio') && !byId.get(id)?.radio) throw new Error('ترميز الفيديو يتطلب وضع التوافق.')
      if (!MediaSource.isTypeSupported(mime))
        throw new Error('مشغل النظام لا يدعم هذا الترميز. افتح البرنامج من Edge أو Chrome.')
      sb = stream.addSourceBuffer(mime)
      data = init
      init = null
    }
    if (sb.updating) await waitEvent(sb, 'updateend', sig)
    if (n !== requestNo) return
    if (sb.buffered.length && sb.buffered.end(sb.buffered.length - 1) - sb.buffered.start(0) > 60) {
      const end = sb.buffered.end(sb.buffered.length - 1)
      if (paused && end - v.currentTime > 51) v.currentTime = end - 45
      sb.remove(0, end - 50)
      await waitEvent(sb, 'updateend', sig)
    }
    sb.appendBuffer(data)
    await waitEvent(sb, 'updateend', sig)
    if (n !== requestNo) return
    if (!appended && sb.buffered.length && sb.buffered.end(0) - sb.buffered.start(0) >= 1.6) {
      appended = true
      resume()
    }
  }
}
function installPlayback(n) {
  v.onplaying = () => {
    if (n !== requestNo) return
    clearTimeout(watchdog)
    curtain('')
    setIcon('play', 'Pause')
    lastSuccess = Date.now()
    paused = false
    retrying = 0
    wake()
    if (!localFile && playingTicket) {
      api('playing', { id: playingTicket }).catch(() => {})
      api('heartbeat')
        .then((p) => {
          if (p.ticket === playingTicket) tracks = p.tracks || []
        })
        .catch(() => {})
    }
    if (v.videoWidth === 0 && !localFile && byId.get(id)?.radio)
      curtain(byId.get(id).name, 'بث إذاعي مباشر', 'Radio')
  }
  v.onerror = () => {
    if (n === requestNo) failed('تعذّر تشغيل هذا الملف أو البث.', n)
  }
  v.onended = () => {
    if (n !== requestNo) return
    if (localFile) {
      setIcon('play', 'Play')
      return
    }
    failed('انتهى البث.', n)
  }
}
function failed(msg, n) {
  if (requestNo !== n || stopped) return
  const sid = id,
    tr = selectedTrack,
    local = localFile
  if (!lastSuccess && playingTicket) direct = false
  clearVideo()
  pending = ''
  setIcon('play', 'Play')
  if (local) {
    curtain('تعذّر تشغيل الملف', 'اختر ملفًا بصيغة متوافقة مثل MP4 أو MP3.', 'CircleAlert')
    return
  }
  if (online && retrying < 3 && sid) {
    retrying++
    curtain('إعادة الاتصال بالبث…', 'جارٍ طلب رابط جديد من الرسيفر')
    const ticket = requestNo
    setTimeout(() => {
      if (requestNo === ticket && !stopped) start(sid, false, true, tr, true)
    }, 600 * retrying)
  } else {
    stopped = true
    curtain('تعذّر تشغيل القناة', msg || 'اختر قناة أخرى أو أعد المحاولة.', 'CircleAlert', true)
    api('stop').catch(() => {})
  }
}
async function start(sid, tune = false, fresh = false, track = 0, again = false) {
  if (!online || !sid || tuning) return
  tune = tune && remoteControl
  if (!again) { retrying = 0; direct = !compatible }
  clearVideo()
  const n = requestNo
  id = sid
  pending = sid
  localFile = false
  stopped = false
  selectedTrack = track
  lastSeen = sid
  followPause = Date.now() + 6500
  $('like').disabled = false
  $('meter').disabled = false
  $('epg').disabled = false
  $('rows')
    .querySelectorAll('.active')
    .forEach((e) => e.classList.remove('active'))
  $('rows')
    .querySelector('[data-id="' + sid + '"]')
    ?.classList.add('active')
  clearGuide()
  setSignal(null)
  setDetails()
  curtain(tune ? 'جارٍ تغيير القناة…' : 'جارٍ فتح البث…', byId.get(sid)?.name || 'Senator Black AI')
  controller = new AbortController()
  try {
    const r = await api('play', { id: sid, tune, track, fresh, direct }, controller.signal)
    if (requestNo !== n) return
    pending = ''
    playingTicket = r.ticket
    followPause = Date.now() + 4000
    watchdog = setTimeout(() => failed('لم يصل فيديو صالح من القناة خلال مهلة التشغيل.', n), 17000)
    installPlayback(n)
    attach(r.ticket, n, controller.signal).catch((e) => failed(e.message, n))
    setTimeout(() => {
      if (requestNo === n) {
        guide()
        pollSignal()
      }
    }, 1600)
  } catch (e) {
    if (n === requestNo) {
      pending = ''
      failed(e.message, n)
    }
  }
}
async function stop() {
  stopped = true
  pending = ''
  clearVideo()
  setIcon('play', 'Play')
  curtain('تم إيقاف البث', 'اضغط تشغيل للعودة إلى القناة.', 'CircleStop')
  if (localFile) {
    localFile = false
    id = ''
    if (!online) {
      setOffline()
      return
    }
    $('meter').disabled = $('epg').disabled = false
    setDetails()
    clearGuide()
    curtain('اختر قناة لبدء المشاهدة', '', 'MonitorPlay')
    return
  }
  if (online) await api('stop').catch(() => {})
}
function togglePlay() {
  if (pending) return
  if (stopped || !v.src) {
    if (localFile) {
      loadFile()
      return
    }
    if (id && online) start(id, false, true)
    else if (visible.length) start(visible[0].id, true)
    return
  }
  if (v.paused) {
    paused = false
    if (!localFile) syncToLive()
    resume()
  } else {
    v.pause()
    paused = true
    $('flag').hidden = true
    setIcon('play', 'Play')
    wake()
  }
}
function jump(d) {
  if (!visible.length || !online) return
  const pos = visible.findIndex((c) => c.id === id),
    i = pos < 0 ? 0 : (pos + d + visible.length) % visible.length
  if (i >= drawn) appendRows(i - drawn + 40)
  start(visible[i].id, true)
  $('rows').querySelector('.active')?.scrollIntoView({ block: 'nearest' })
}
$('next').onclick = () => jump(1)
$('prev').onclick = () => jump(-1)
$('stop').onclick = stop
$('play').onclick = togglePlay
$('retry').onclick = () => start(id, false, true)
function muteIcon() {
  setIcon('mute', v.muted || !v.volume ? 'VolumeX' : v.volume < 0.4 ? 'Volume1' : 'Volume2')
  $('mute').title = v.muted ? 'تشغيل الصوت' : 'كتم الصوت'
}
$('mute').onclick = () => {
  v.muted = !v.muted
  if (!v.muted && !v.volume) {
    v.volume = 0.6
    $('volume').value = 60
  }
  muteIcon()
}
v.onvolumechange = muteIcon
$('volume').oninput = () => {
  v.muted = false
  v.volume = Number($('volume').value) / 100
}
$('volume').onchange = () => api('volume', { volume: v.volume }).catch(() => {})
$('audio').onclick = async () => {
  if (playingTicket) {
    try {
      const p = await api('heartbeat')
      if (p.ticket === playingTicket) tracks = p.tracks || []
    } catch {}
  }
  popup('الصوت', !tracks.length ? '<p>لا توجد مسارات صوتية إضافية متاحة حاليًا.</p>' : '')
  tracks.forEach((s, k) =>
    choice(
      'المسار ' + (k + 1) + '   ·   ' + (s || 'صوت'),
      k === selectedTrack ? 'Check' : 'AudioLines',
      () => {
        closeModal()
        if (k !== selectedTrack) start(id, false, true, k)
      },
      k === selectedTrack,
    ),
  )
}
let ratio = 0
$('ratio').onclick = () => {
  ratio = (ratio + 1) % 3
  v.style.objectFit = ['contain', 'cover', 'fill'][ratio]
  toast(['الحجم الأصلي', 'تكبير لملء الشاشة', 'تمديد الصورة'][ratio])
}
$('pip').hidden = !document.pictureInPictureEnabled
$('pip').onclick = async () => {
  try {
    if (document.pictureInPictureElement) await document.exitPictureInPicture()
    else await v.requestPictureInPicture()
  } catch {
    toast('شغّل قناة فيديو أولًا.')
  }
}
function full() {
  if (document.fullscreenElement) document.exitFullscreen()
  else
    $('screen')
      .requestFullscreen()
      .catch(() => toast('تعذّر فتح ملء الشاشة.'))
}
$('full').onclick = full
v.ondblclick = full
document.onfullscreenchange = () => {
  setIcon('full', document.fullscreenElement ? 'Minimize' : 'Maximize')
  wake()
}
function wake() {
  clearTimeout(idleTimer)
  $('screen').classList.remove('idle')
  if (!v.paused && !stopped && !pending)
    idleTimer = setTimeout(() => {
      if (!v.paused && !document.querySelector('.controls:hover')) $('screen').classList.add('idle')
    }, 3200)
}
$('screen').onmousemove = wake
$('screen').onmouseleave = () => {
  wake()
}
$('toggleList').onclick = () => {
  if (!online) return
  const wide = $('watch').classList.toggle('wide')
  setIcon('toggleList', wide ? 'PanelRightOpen' : 'PanelRightClose')
}
async function loadFile() {
  closeModal()
  const input = plain('input')
  input.type = 'file'
  input.accept = 'video/*,audio/*'
  input.onchange = async () => {
    const file = input.files[0]
    if (!file) return
    if (online) api('stop').catch(() => {})
    clearVideo()
    localFile = true
    pending = ''
    stopped = false
    id = ''
    view = 'tv'
    setSignal(null)
    clearGuide()
    $('watch').hidden = false
    $('landing').hidden = true
    $('watch').classList.toggle('wide', !online)
    $('library').hidden = !online
    $('like').disabled = $('meter').disabled = $('epg').disabled = true
    $('title').textContent = file.name
    $('freq').textContent = 'ملف محلي'
    $('nowLogo').innerHTML = icon('FileVideo')
    curtain('جارٍ فتح الملف…')
    const n = requestNo
    installPlayback(n)
    objectURL = URL.createObjectURL(file)
    v.src = objectURL
    resume()
  }
  input.click()
}
window.addEventListener('keydown', (e) => {
  if (e.target.matches('input,textarea,select') || $('modal').open || view !== 'tv' || e.ctrlKey || e.altKey)
    return
  let action = {
    ' ': togglePlay,
    arrowdown: () => jump(1),
    arrowup: () => jump(-1),
    m: () => $('mute').click(),
    l: () => $('toggleList').click(),
    '/': () => {
      $('watch').classList.remove('wide')
      $('search').focus()
    },
    f: full,
  }[e.key.toLowerCase()]
  if (action) {
    e.preventDefault()
    action()
    wake()
  }
})
async function pollRemote() {
  if (!online || pending || localFile || Date.now() < followPause || pollRemote.running) return
  pollRemote.running = true
  let g = gen
  try {
    let s = await api('current')
    if (g !== gen || pending || localFile || Date.now() < followPause) return
    connected(true)
    failureCount = 0
    if (s.id) {
      lastSeen = s.id
      if (follow && s.id !== id && !stopped) start(s.id, false, true)
    }
  } catch (e) {
    if (g === gen && online) {
      failureCount++
      if (failureCount >= 2) connected(false)
      if (failureCount === 3) toast('تعذّر الاتصال بالرسيفر. سأحاول مرة أخرى.')
    }
  } finally {
    pollRemote.running = false
  }
}
setInterval(pollRemote, 4000)
setInterval(() => {
  if (!scanning) pollSignal()
}, 15000)
setInterval(() => {
  if (!scanning) guide()
}, 75000)
setInterval(async () => {
  try {
    const p = await api('heartbeat')
    if (!localFile && p.ticket && p.ticket === playingTicket) {
      tracks = p.tracks || []
      if (p.message && !pending && v.readyState < 2) {
        failed(p.message, requestNo)
        return
      }
      if (!stopped && !paused && lastSuccess) {
        if (v.currentTime > playHead + 0.02) {
          playHead = v.currentTime
          lastSuccess = Date.now()
        } else if (Date.now() - lastSuccess > 8500) failed('توقف وصول الصورة من الرسيفر.', requestNo)
      }
    }
  } catch {}
}, 2200)
$('quit').onclick = async () => {
  ++connectSerial
  clearVideo()
  online = false
  await api('quit').catch(() => {})
  window.close()
  document.body.innerHTML =
    '<main id="landing"><h2>تم إغلاق البرنامج</h2><p>يمكنك إغلاق هذه النافذة.</p></main>'
}
window.addEventListener('pagehide', () => {
  if (online)
    fetch('api', {
      method: 'POST',
      keepalive: true,
      headers: { 'Content-Type': 'application/json', 'X-UT4B': 'desktop' },
      body: JSON.stringify({ action: 'stop', gen }),
    }).catch(() => {})
})
async function boot() {
  try {
    const s = await api('init')
    fillPrefs(s)
    if (s.ip) {
      $('ip').value = s.ip
      connect(false)
    }
  } catch (e) {
    showMessage(e.message)
  }
}
boot()
