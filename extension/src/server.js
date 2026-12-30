// Shared by extension pages and the worker. Never loaded into the OJ page.
'use strict'
const TeamServer = (() => {
  const blocked = ['luogu.com.cn','luogu.com','luogu.org','luogu.cn','lgapi.cn']
  function parse(input) {
    const raw = typeof input==='string' ? input.trim() : ''
    if (!/^https?:\/\/[^\s/?#@\\%]+\/?$/i.test(raw) || raw.length>512)
      throw Error('请填写完整的服务器地址，例如 https://acm.example.edu，不含路径、账号或查询参数。')
    let url
    try { url = new URL(raw) } catch { throw Error('服务器地址格式不正确，请检查域名和端口。') }
    const host = url.hostname
    if (host.length>253 || !host.split('.').every(x=>/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(x)) ||
        url.port==='0' || /:\/?$/.test(raw) || url.pathname!=='/' || url.username || url.password)
      throw Error('请检查服务器域名和端口。')
    if (url.protocol!=='https:' && !['127.0.0.1','localhost'].includes(host))
      throw Error('校队服务器请使用 HTTPS。HTTP 仅支持本机 127.0.0.1 或 localhost。')
    if (blocked.some(d=>host===d || host.endsWith('.'+d)))
      throw Error('请填写校队服务器地址，不能使用洛谷站点。')
    return {
      origin:url.origin,
      api:url.origin+'/api/v1/passive/luogu/',
      pattern:url.protocol+'//'+host+'/*'
    }
  }
  function permission(server) {
    return {origins:[server.pattern]}
  }
  return {parse,permission}
})()
