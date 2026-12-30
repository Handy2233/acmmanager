// Only the extension settings page can select an origin. Content scripts
// cannot supply an endpoint, credential or arbitrary request body.
'use strict'
importScripts('server.js')
const defaultServer = TeamServer.parse(chrome.runtime.getManifest().homepage_url)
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

async function post(server, route, data, token, signal) {
  if (!await chrome.permissions.contains(TeamServer.permission(server))) throw Error('permission')
  const headers = {'Content-Type':'application/json'}
  if (token) headers.Authorization = 'Bearer ' + token
  return fetch(server.api + route, {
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
async function badge(d) {
  const label = !d ? '' : !d.enabled ? '停' : d.error ? '!' : Object.keys(d.queue).length ? '…' : '开'
  await chrome.action.setBadgeBackgroundColor({color:d?.error ? '#ad4a17' : '#137563'})
  await chrome.action.setBadgeText({text:label})
}
async function persist(d) {
  await store.set({device:d})
  await badge(d)
}

async function pair(server,msg) {
  if (!/^[\w-]{43}$/.test(msg.code) || msg.consent !== true) return {error:'请核对配对码并确认授权。'}
  let res
  try { res = await post(server,'pair',{code:msg.code}) }
  catch { return {error:'暂时连接不到校队服务，请检查网络及服务器地址。'} }
  if (!res.ok) return {error:'配对失败，请在本人的校队账号中重新生成配对码。'}
  const data = await res.json()
  if (!/^[1-9]\d{0,11}$/.test(data.uid) || !/^[\w-]{43}$/.test(data.token) ||
      !(Date.parse(data.expiresAt)>Date.now())) return {error:'校队服务响应异常。'}
  const device = {api:server.api, enabled:true, uid:data.uid, token:data.token, expiresAt:data.expiresAt,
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

async function loadState() {
  await trusted
  const {device:d,origin}=await store.get(['device','origin'])
  // v1.0 stored its build-time endpoint only in the pairing. Preserve this
  // address on upgrade, even if the new package has a different default.
  const server=origin ? TeamServer.parse(origin)
    : d?.api ? TeamServer.parse(new URL(d.api).origin) : defaultServer
  if (!origin) await store.set({origin:server.origin})
  if (!d) return {server}
  if (d.api!==server.api || !(Date.parse(d.expiresAt)>Date.now())) {
    if (d.enabled || d.token) {
      d.enabled=false
      d.token=null
      d.error='校队地址已变更或设备授权到期，请移除本机配对后重新连接。'
      await persist(d)
    }
  } else if (d.enabled && !await chrome.permissions.contains(TeamServer.permission(server))) {
    // Preserve the pairing and its queue if access was revoked in Chrome.
    uploading?.abort()
    d.enabled=false
    await session.clear()
    await chrome.alarms.clear(alarm)
    await persist(d)
  }
  return {server,device:d}
}

async function status({server,device}) {
  return {
    origin:server.origin, ...summary(device),
    permitted:await chrome.permissions.contains(TeamServer.permission(server))
  }
}

async function settings(state) {
  const {parked={}}=await store.get('parked')
  // An offline upload is not a failure to read the current settings.
  const {origin,paired,enabled,expired,pending,watching,permitted}=await status(state)
  return {origin,paired,enabled,expired,pending,watching,permitted,
    defaultOrigin:defaultServer.origin,saved:Object.keys(parked)}
}

async function changeServer(state,msg) {
  const {server,device}=state
  const next=TeamServer.parse(msg.origin)
  if (msg.previous!==server.origin) return {error:'当前地址已变更，请重新打开设置。'}
  if (!await chrome.permissions.contains(TeamServer.permission(next))) {
    return {error:'未获得该服务器的连接权限，地址未更改。'}
  }
  if (server.origin===next.origin) return settings(state)
  const {parked={}}=await store.get('parked')
  const restored=parked[next.origin]
  if (restored && restored.api!==next.api) return {error:'已保存的配对与目标地址不一致，未切换。'}
  if (device) parked[server.origin]={...device,enabled:false}
  delete parked[next.origin]
  // Switching servers is atomic. Leave all credentials, unfinished verdicts
  // and queued uploads with their original server, including its port.
  uploading?.abort('server-switch')
  forceRetry=false
  try {
    await store.set({origin:next.origin,device:restored ? {...restored,enabled:false} : null,parked})
  } catch {
    await schedule(device)
    return {error:'无法保存新地址。请检查插件本机存储空间，原服务器保持不变。'}
  }
  await session.clear()
  await chrome.alarms.clear(alarm)
  if (server.pattern!==next.pattern && !chrome.runtime.getManifest().host_permissions.includes(server.pattern)) {
    await chrome.permissions.remove(TeamServer.permission(server)).catch(()=>{})
  }
  const current=await loadState()
  await badge(current.device)
  return settings(current)
}

async function checkHealth(server) {
  if (!await chrome.permissions.contains(TeamServer.permission(server))) return {error:'请先保存地址并允许访问。'}
  try {
    const res=await fetch(server.origin+'/healthz',{
      credentials:'omit',cache:'no-store',redirect:'error',referrerPolicy:'no-referrer',
      signal:AbortSignal.timeout(6000)
    })
    if (res.ok && (await res.json()).status==='ok') return {ok:true}
  } catch { /* only a fixed summary is displayed */ }
  return {error:'未通过连接测试，请检查地址、网络和服务器的 /healthz 接口。'}
}

// Never hold the message queue across an upload. If a final result arrives
// during a slow pending upload, the pending acknowledgement must not erase it.
async function acknowledge(api,token,k,item,status) {
  const {device:d}=await loadState()
  if (!d?.enabled || d.api!==api || d.token!==token) return false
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
    await session.set({[tab]:{api:d.api,at:now,pid:msg.problemKey,mode:msg.mode==='contest'?'contest':'practice'}})
    return
  }
  const id=url.pathname.match(/^\/record\/([1-9]\d{0,18})\/?$/)?.[1]
  if (!id || msg.submissionId!==id) return
  const k=key(id)
  const watched=d.watches[k]
  const keys=[tab,'tab:'+sender.tab.openerTabId]
  const intents=await session.get(keys)
  const intentKey=keys.find(t=>intents[t]?.api===d.api && now-intents[t].at<windowMs)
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
  serialize(loadState).then(async ({server,device:d})=>{
    const force=forceRetry
    forceRetry=false
    if (!d?.enabled || !d.token || controller.signal.aborted || (!force && d.retryAt>Date.now())) return
    const next=Object.entries(d.queue)[0]
    if (!next) return
    const [k,item]=next
    let status
    const timer=setTimeout(()=>controller.abort(),10000)
    try { status=(await post(server,'events',item,d.token,controller.signal)).status }
    catch { /* the alarm retries only against the team service */ }
    finally { clearTimeout(timer) }
    return serialize(()=>controller.signal.aborted && controller.signal.reason==='server-switch'
      ? false : acknowledge(d.api,d.token,k,item,status))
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
  const state=await loadState()
  const {server,device:d}=state
  if (d) for (const [k,w] of Object.entries(d.watches)) {
    if (w.at*1000<Date.now()-week) delete d.watches[k]
  }
  if (sender.url===chrome.runtime.getURL('settings.html')) {
    if (msg.type==='settings') return settings(state)
    if (msg.type==='changeServer') return changeServer(state,msg)
    if (msg.type==='testServer' && msg.origin===server.origin) return checkHealth(server)
    return {error:'请先保存当前地址。'}
  }
  if (sender.url!==chrome.runtime.getURL('popup.html')) return observe(d,msg,sender)
  if (msg.type==='summary') return status(state)
  if (msg.origin!==server.origin) return {error:'服务器已切换，请重新打开插件。'}
  switch(msg.type) {
    case 'pair': if (!d) return pair(server,msg); break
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
      if (d.enabled) requestFlush(true)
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
chrome.permissions.onRemoved.addListener(()=>{serialize(loadState)})
chrome.tabs.onRemoved.addListener(id=>{session.remove('tab:'+id)})
