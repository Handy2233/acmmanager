'use strict'
const $ = id => document.getElementById(id)
const origin = new URL(chrome.runtime.getManifest().homepage_url).origin
$('host').textContent = origin
$('open').onclick = () => chrome.tabs.create({url:origin+'/#/accounts'})
let busy=false
async function action(type,extra={}) {
  if (busy) return
  busy=true
  const controls=document.querySelectorAll('button:not(#open)')
  for (const button of controls) button.disabled=true
  let info
  try {
    info=await chrome.runtime.sendMessage({type,...extra})
    if(!info) throw Error()
    $('error').textContent=info.error||''
    if (info.paired==null) return
    $('state').textContent=info.expired?'已失效':!info.paired?'未配对':info.enabled?'记录中':'已暂停'
    $('connect').hidden=info.paired
    $('paired').hidden=!info.paired
    if (!info.paired) return
    $('account').textContent='洛谷 UID · '+info.uid
    for (const key of ['sent','pending','watching']) $(key).textContent=info[key]
    $('last').textContent=info.last?'上次上传 '+new Date(info.last).toLocaleString('zh-CN'):'尚无已上传记录'
    $('toggle').textContent=info.enabled?'暂停记录':'恢复记录'
  } catch {
    $('error').textContent='操作失败，请重新打开插件后再试。'
  } finally {
    for (const button of controls) button.disabled=false
    $('toggle').disabled=!!info?.expired
    $('retry').disabled=!info?.enabled||!info.pending||info.expired
    busy=false
  }
}
$('connect').onsubmit=e=>{
  e.preventDefault()
  const code=$('code').value.trim()
  $('code').value=''
  action('pair',{code,consent:$('consent').checked})
}
$('toggle').onclick=()=>action('toggle')
$('retry').onclick=()=>action('retry')
$('forget').onclick=()=>{
  if (confirm('确认移除本机配对并清空未上传记录？')) {
    $('consent').checked=false
    action('forget')
  }
}
action('summary')
chrome.storage.onChanged.addListener((changes,area)=>{
  if (area==='local' && changes.device) action('summary')
})
