'use strict'
const $=id=>document.getElementById(id)
const address=$('address')
let current
let busy=false
function message(text, bad=false) {
  $('result').textContent=text
  $('result').classList.toggle('bad',bad)
}
function controls() {
  address.disabled=busy || !current
  $('save').disabled=address.disabled
  $('test').disabled=address.disabled || !current?.permitted
  for (const button of $('choices').children) button.disabled=address.disabled
}
function updateHint() {
  address.removeAttribute('aria-invalid')
  message('')
  let target
  try { target=TeamServer.parse(address.value) } catch {}
  const switching=target && target.origin!==current.origin
  $('plaintext').hidden=!target?.origin.startsWith('http://')
  $('save').textContent=switching ? '保存并切换' : current.permitted ? '保存地址' : '允许访问'
  $('test').disabled=busy || !current.permitted || switching || !target
  $('notice').hidden=!switching
  if (switching) {
    const resume=current.saved.includes(target.origin)
    $('notice').textContent=resume
      ? '此地址有已保存的配对。切换后请在插件中手动恢复。'
      : '首次使用此地址，请保存后从新工作台获取配对码。'
  }
}
function showStatus(info) {
  current=info
  $('current').textContent=info.origin
  $('status').textContent=!info.permitted ? '需要授权' : info.expired ? '配对已过期'
    : !info.paired ? '未配对' : info.enabled ? '记录中' : '已暂停'
  $('queue').hidden=!info.paired
  $('queue').textContent=info.paired ? '待上传 '+info.pending+' 条 · 待出结果 '+info.watching+' 条' : ''
}
function render(info) {
  showStatus(info)
  address.value=info.origin
  $('choices').replaceChildren()
  const options=new Set([info.defaultOrigin,...info.saved])
  for (const origin of options) {
    const button=document.createElement('button')
    button.type='button'
    button.textContent=origin===info.defaultOrigin ? '填入默认地址' : origin
    button.title=origin
    button.onclick=()=>{address.value=origin;updateHint();address.focus()}
    $('choices').append(button)
  }
  controls()
  updateHint()
}
async function send(msg) {
  const reply=await chrome.runtime.sendMessage(msg)
  if (!reply) throw Error('操作失败，请重新打开设置。')
  if (reply.error) throw Error(reply.error)
  return reply
}

address.oninput=updateHint
$('form').onsubmit=async e=>{
  e.preventDefault()
  if (!current || busy) return
  let server
  try { server=TeamServer.parse(address.value) }
  catch (err) {
    address.setAttribute('aria-invalid','true')
    message(err.message,true)
    address.focus()
    return
  }
  busy=true
  controls()
  try {
    // Chrome requires this request to originate from the user's click.
    const granted=await chrome.permissions.request(TeamServer.permission(server))
    if (!granted) throw Error('未允许连接，原服务器保持不变。')
    const previous=current.origin
    const info=await send({type:'changeServer',previous,origin:server.origin})
    render(info)
    message(previous===info.origin ? '已保存。可以测试当前连接。'
      : info.expired ? '已切换。请移除失效配对并重新配对。'
      : info.paired ? '已切换。请打开插件，点击「恢复记录」。'
      : '已切换。请打开插件，使用新服务器的配对码。')
  } catch(err) {
    message(err.message,true)
  } finally {
    busy=false
    controls()
    if (server.origin!==current.origin) $('test').disabled=true
  }
}
$('test').onclick=async()=>{
  if(!current || busy) return
  busy=true
  controls()
  message('正在测试校队服务…')
  try {
    await send({type:'testServer',origin:current.origin})
    message('连接正常。此检查只验证服务可达，不使用配对码。')
  } catch(err) { message(err.message,true) }
  finally { busy=false;controls() }
}
async function refresh() {
  if (busy) return
  try {
    const info=await send({type:'settings'})
    if (busy) return
    if (!current || current.origin!==info.origin) render(info)
    else {
      const changed=current.permitted!==info.permitted
      showStatus(info)
      if (changed) updateHint()
    }
  } catch(err) { message(err.message,true) }
}
refresh()
chrome.storage.onChanged.addListener((changes,area)=>{
  if (area==='local' && (changes.origin || changes.device)) refresh()
})
chrome.permissions.onAdded.addListener(refresh)
chrome.permissions.onRemoved.addListener(refresh)
