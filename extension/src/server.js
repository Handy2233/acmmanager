// Shared by extension pages and the worker. Never loaded into the OJ page.
'use strict'
const TeamServer = (() => {
  const blocked = ['luogu.com.cn','luogu.com','luogu.org','luogu.cn','lgapi.cn']
  // Accept only canonical IPv4 literals. Never rely on DNS resolving a
  // hostname to a private address, or allow URL shorthand such as 10.1.
  function privateIPv4(host) {
    const octets=host.split('.').map(Number)
    if (octets.length!==4 || octets.some(n=>!Number.isInteger(n)||n<0||n>255)) return false
    const [a,b]=octets
    return a===10 || (a===172 && b>=16 && b<=31) || (a===192 && b===168)
  }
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
    if (url.protocol==='http:') {
      const literal=raw.slice(7).split(/[/:]/,1)[0].toLowerCase()
      if (literal!==host || (!['127.0.0.1','localhost'].includes(host) && !privateIPv4(host)))
        throw Error('HTTP 仅支持本机或私有局域网 IPv4 地址，公网请使用 HTTPS。')
    }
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
