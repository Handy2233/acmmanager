// Only this worker can contact the fixed team service. The page does not
// supply an endpoint, request headers, credential, or arbitrary request body.
'use strict'
const api = new URL(chrome.runtime.getManifest().homepage_url).origin + '/api/v1/passive/luogu/'
const trusted = chrome.storage.local.setAccessLevel({accessLevel:'TRUSTED_CONTEXTS'})
const store = chrome.storage.local
const session = chrome.storage.session
const alarm = 'team-upload'
const validID = /^[1-9]\d{0,18}$/
const validPID = /^[A-Z][A-Z0-9_]{1,99}$/
const verdicts = new Set(['PENDING','AC','WA','RE','TLE','MLE','CE','OLE','PE','PARTIAL','UKE','UNACCEPTED','INVALID'])
const modes = new Set(['practice','contest','virtual','unofficial'])
const windowMs = 120000
const week = 7 * 86400000
const key = id => 'submission:' + id

async function post(route, data, token, signal) {
  const headers = {'Content-Type':'application/json'}
  if (token) headers.Authorization = 'Bearer ' + token
  return fetch(api + route, {
    method:'POST', headers, body:JSON.stringify(data),
    credentials:'omit', cache:'no-store', redirect:'error', referrerPolicy:'no-referrer',
    signal:signal || AbortSignal.timeout(10000)
  })
}

function summary(d) {
  if (!d) return {paired:false}
  return {
    paired:true, uid:d.uid, expiresAt:d.expiresAt, enabled:d.enabled,
    pending:Object.keys(d.queue).length, watching:Object.keys(d.watches).length,
    sent:d.sent, last:d.last, error:d.error, expired:!d.token || Date.parse(d.expiresAt)<=Date.now()
  }
}
async function persist(d) {
  await store.set({device:d})
  const label = !d ? '' : !d.enabled ? '停' : d.error ? '!' : Object.keys(d.queue).length ? '…' : '开'
  await chrome.action.setBadgeBackgroundColor({color:d?.error ? '#ad4a17' : '#137563'})
  await chrome.action.setBadgeText({text:label})
}

async function pair(msg) {
  if (!/^[\w-]{43}$/.test(msg.code) || msg.consent !== true) return {error:'请核对配对码并确认授权。'}
  let res
  try { res = await post('pair',{code:msg.code}) }
  catch { return {error:'暂时连接不到校队服务，请检查网络及服务器地址。'} }
  if (!res.ok) return {error:'配对失败，请在本人的校队账号中重新生成配对码。'}
  const data = await res.json()
  if (!/^[1-9]\d{0,11}$/.test(data.uid) || !/^[\w-]{43}$/.test(data.token) ||
      !(Date.parse(data.expiresAt)>Date.now())) return {error:'校队服务响应异常。'}
  const device = {api, enabled:true, uid:data.uid, token:data.token, expiresAt:data.expiresAt,
    watches:{},queue:{},sent:0,last:null,error:'',failures:0}
  await session.clear()
  await chrome.alarms.clear(alarm)
  await persist(device)
  return summary(device)
}

async function schedule(d) {
  if (!d?.enabled || !d.token || !Object.keys(d.queue).length) {
    await chrome.alarms.clear(alarm)
    return
  }
  const wait = Math.min(60,2**Math.min(6,d.failures))
  await chrome.alarms.create(alarm,{delayInMinutes:wait})
}

async function loadDevice() {
  await trusted
  const {device:d}=await store.get('device')
  if (!d) return
  if (d.api!==api || Date.parse(d.expiresAt)<=Date.now()) {
    if (d.enabled || d.token) {
      d.enabled=false
      d.token=null
      d.error='校队地址已变更或设备授权到期，请移除本机配对后重新连接。'
      await persist(d)
    }
  }
  return d
}

// Never hold the message queue across an upload. If a final result arrives
// during a slow pending upload, the pending acknowledgement must not erase it.
async function acknowledge(token,k,item,status) {
  const d=await loadDevice()
  if (!d?.enabled || d.token!==token) return false
  const unchanged=d.queue[k]?.verdict===item.verdict
  if (status===204) {
    if (unchanged) delete d.queue[k]
    d.last=Date.now()
    d.sent++
    d.failures=0
    d.retryAt=0
    if (!d.rejected) d.error=''
  } else if (status===401 || status===403) {
    d.enabled=false
    d.token=null
    d.error='设备授权已失效，请移除本机配对后重新连接。'
  } else if ([400,409,413,422].includes(status)) {
    if (unchanged) delete d.queue[k]
    delete d.watches[k]
    d.rejected=true
    d.error='有记录被校队服务拒收，原有成绩未变。请核对账号或联系教练。'
  } else {
    d.failures++
    d.retryAt=Date.now()+Math.min(60,2**Math.min(6,d.failures))*60000
    d.error='连接暂不可用，记录已保存在本机，稍后重试。'
  }
  await persist(d)
  await schedule(d)
  return d.enabled && !d.retryAt && Object.keys(d.queue).length>0
}

function source(sender) {
  if (sender.frameId!==0 || sender.tab?.id==null || sender.tab.incognito) return
  const url=new URL(sender.url)
  if (!['https://www.luogu.com.cn','https://www.luogu.com'].includes(url.origin)) return
  return url
}

async function observe(d, msg, sender) {
  if (!d?.enabled || !d.token || Date.parse(d.expiresAt)<=Date.now()) return
  const url=source(sender)
  if (!url) return
  const now=Date.now()
  const tab='tab:'+sender.tab.id
  if (msg.type==='submit') {
    if (!/^\/(problem|contest)\//.test(url.pathname) || msg.uid!==d.uid || !validPID.test(msg.problemKey)) {
      await session.remove(tab)
      return
    }
    await session.set({[tab]:{at:now,pid:msg.problemKey,mode:msg.mode==='contest'?'contest':'practice'}})
    return
  }
  const id=url.pathname.match(/^\/record\/([1-9]\d{0,18})\/?$/)?.[1]
  if (!id || msg.submissionId!==id) return
  const k=key(id)
  const watched=d.watches[k]
  const keys=[tab,'tab:'+sender.tab.openerTabId]
  const intents=await session.get(keys)
  const intentKey=keys.find(t=>intents[t] && now-intents[t].at<windowMs)
  if (!intentKey && !watched) return
  if (msg.type==='watch') return {allowed:true}
  if (msg.type!=='result' || msg.uid!==d.uid || msg.viewer!==d.uid ||
      !validID.test(id) || !validPID.test(msg.problemKey) || !verdicts.has(msg.verdict) ||
      !Number.isSafeInteger(msg.submittedAt) || msg.submittedAt>now/1000+120) return
  const intent=intents[intentKey]
  if (watched) {
    if (watched.at!==msg.submittedAt || watched.pid!==msg.problemKey || now-watched.at*1000>week) return
  } else if (intent.pid!==msg.problemKey || msg.submittedAt*1000<intent.at-10000 || msg.submittedAt*1000>intent.at+windowMs) return
  const mode=watched?.mode || (modes.has(msg.mode) ? msg.mode : intent.mode)
  const item={uid:d.uid,submissionId:id,problemKey:msg.problemKey,submittedAt:msg.submittedAt,mode,verdict:msg.verdict}
  if (item.verdict!=='PENDING' && Number.isFinite(msg.score) && msg.score>=0 && msg.score<=1e9) item.score=msg.score
  if (Object.keys(d.queue).length>=500 && !d.queue[k]) {
    d.error='待传记录已达 500 条，请检查校队服务。'
    await persist(d)
    return
  }
  if (item.verdict==='PENDING') {
    if (watched) return {accepted:true}
    d.watches[k]={at:item.submittedAt,pid:item.problemKey,mode}
  } else {
    delete d.watches[k]
  }
  d.queue[k]=item
  await persist(d)
  await schedule(d)
  if (!watched) await session.remove(intentKey)
  requestFlush()
  return {accepted:true}
}

// Serialize updates across tabs and popup actions. Never return the stored
// device object, even to the extension UI.
let actions=Promise.resolve()
function serialize(task) {
  const p=actions.then(task)
  actions=p.catch(()=>{})
  return p
}
let uploading
let forceRetry=false
function requestFlush(force=false) {
  forceRetry ||= force
  if (uploading) return
  const controller=new AbortController()
  uploading=controller
  serialize(loadDevice).then(async d=>{
    const force=forceRetry
    forceRetry=false
    if (!d?.enabled || !d.token || controller.signal.aborted || (!force && d.retryAt>Date.now())) return
    const next=Object.entries(d.queue)[0]
    if (!next) return
    const [k,item]=next
    let status
    const timer=setTimeout(()=>controller.abort(),10000)
    try { status=(await post('events',item,d.token,controller.signal)).status }
    catch { /* the alarm retries only against the team service */ }
    finally { clearTimeout(timer) }
    return serialize(()=>acknowledge(d.token,k,item,status))
  }).catch(()=>false).then(more=>{
    uploading=undefined
    if (more || forceRetry && !controller.signal.aborted) {
      const retry=forceRetry
      forceRetry=false
      requestFlush(retry)
    }
  })
}
async function handle(msg,sender) {
  await trusted
  if (sender.id!==chrome.runtime.id) return
  const d=await loadDevice()
  if (d) for (const [k,w] of Object.entries(d.watches)) {
    if (w.at*1000<Date.now()-week) delete d.watches[k]
  }
  if (sender.url!==chrome.runtime.getURL('popup.html')) return observe(d,msg,sender)
  switch(msg.type) {
    case 'summary': return summary(d)
    case 'pair': if (!d) return pair(msg); break
    case 'forget':
      uploading?.abort()
      await chrome.alarms.clear(alarm)
      await session.clear()
      await store.remove('device')
      await chrome.action.setBadgeText({text:''})
      return summary(null)
    case 'toggle':
      if (!d?.token) break
      d.enabled=!d.enabled
      if (!d.enabled) uploading?.abort()
      await session.clear()
      await persist(d)
      await schedule(d)
      if (d.enabled) requestFlush()
      return summary(d)
    case 'retry': requestFlush(true); return summary(d)
  }
  return {error:'请重新打开插件。'}
}
chrome.runtime.onMessage.addListener((msg,sender,respond)=>{
  serialize(()=>handle(msg,sender)).then(v=>respond(v??null),()=>respond(null))
  return true
})
chrome.alarms.onAlarm.addListener(a=>{if(a.name===alarm)requestFlush()})
chrome.runtime.onStartup.addListener(()=>requestFlush(true))
chrome.runtime.onInstalled.addListener(()=>requestFlush(true))
chrome.tabs.onRemoved.addListener(id=>{session.remove('tab:'+id)})
