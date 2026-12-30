// Isolated, read-only content script. No network APIs, page injections,
// synthetic events, refreshes, form values, editor access or history scans.
(() => {
  'use strict'
  const record = location.pathname.match(/^\/record\/([1-9]\d{0,18})\/?$/)?.[1]
  const id = v => typeof v==='string' || Number.isSafeInteger(v) ? String(v) : ''
  const problem = v => typeof v==='string' && /^[a-z][a-z0-9_]{1,99}$/i.test(v) ? v.toUpperCase() : ''
  const send = msg => chrome.runtime.sendMessage(msg).catch(()=>null)

  // Only read the structured bootstrap data for a specific user gesture
  // or an already admitted result. Never forward the page object.
  function page() {
    const script=document.querySelector('script#lentille-context[type="application/json"]')
    if (!script) return
    try {
      const ctx=JSON.parse(script.textContent)
      if (ctx.status!==200 || !ctx.user?.uid || !ctx.data) return
      return {viewer:id(ctx.user.uid),data:ctx.data}
    } catch { return }
  }

  if (!record) {
    const path=location.pathname.match(/^\/(?:problem\/|contest\/\d+\/problem\/)([A-Za-z0-9_]+)(?:\/submit)?\/?$/)
    if (!path) return
    function submit(e) {
      if (!e.isTrusted || document.visibilityState!=='visible') return
      if (e.type==='click') {
        const button = e.target.closest?.('button,[role=button],a,.btn,.lfe-form-sz-middle')
        if (!button || button.matches(':disabled,[aria-disabled=true]') ||
            !/^(?:提交(?:代码|评测|答案)?|Submit(?: Code)?)(?:\s*[（(].*?[）)])?$/i.test(button.textContent.trim())) return
      }
      if (e.type==='keydown' && (!(e.ctrlKey||e.metaKey)||e.key!=='Enter'||e.repeat)) return
      const ctx=page()
      if (!ctx) return
      const pid=problem(ctx.data.problem?.pid || ctx.data.contestProblem?.problem?.pid || path[1])
      if (!pid) return
      const contest=location.pathname.startsWith('/contest/') || new URL(location.href).searchParams.has('contestId') || !!ctx.data.contest
      send({type:'submit',uid:ctx.viewer,problemKey:pid,mode:contest?'contest':'practice'})
    }
    for (const event of ['click','keydown','submit']) document.addEventListener(event,submit,true)
    return
  }

  // Read only the aggregate indicator. A green testcase, the score or
  // a user-supplied problem title is never enough to infer acceptance.
  const names = new Map([
    ['AC','AC'],['ACCEPT','AC'],['ACCEPTED','AC'],['通过','AC'],['程序通过','AC'],
    ['CE','CE'],['COMPILE ERROR','CE'],['COMPILATION ERROR','CE'],['编译失败','CE'],['编译错误','CE'],
    ['WA','WA'],['WRONG ANSWER','WA'],['答案错误','WA'],
    ['RE','RE'],['RUNTIME ERROR','RE'],['运行时错误','RE'],
    ['TLE','TLE'],['TIME LIMIT EXCEEDED','TLE'],['时间超限','TLE'],
    ['MLE','MLE'],['MEMORY LIMIT EXCEEDED','MLE'],['内存超限','MLE'],
    ['OLE','OLE'],['OUTPUT LIMIT EXCEEDED','OLE'],['输出超限','OLE'],
    ['PE','PE'],['PRESENTATION ERROR','PE'],['格式错误','PE'],
    ['PC','PARTIAL'],['PARTIALLY CORRECT','PARTIAL'],['部分正确','PARTIAL'],
    ['OVERALL UNACCEPTED','UNACCEPTED'],['UNACCEPTED','UNACCEPTED'],['未通过','UNACCEPTED'],
    ['INVALID','INVALID'],['UKE','UKE'],['UNKNOWN ERROR','UKE'],
    ['WAITING','PENDING'],['JUDGING','PENDING'],['PENDING','PENDING'],['评测中','PENDING'],['等待评测','PENDING']
  ])
  const numbers=new Map([[0,'PENDING'],[1,'PENDING'],[2,'CE'],[3,'OLE'],[4,'MLE'],[5,'TLE'],[6,'WA'],[7,'RE'],[11,'INVALID'],[12,'AC'],[14,'UNACCEPTED']])
  function verdict(value) {
    return typeof value==='number' ? numbers.get(value) : names.get(String(value??'').trim().replace(/\s+/g,' ').toUpperCase())
  }
  // Look at labelled summary fields, never the entire result or testcase table.
  function visibleSummary() {
    const found=new Set()
    const scores=new Set()
    function accept(node,isScore) {
      if (!node?.getClientRects().length || node.closest('pre,code,textarea,.testcase,.subtask,.test-case,[contenteditable],.markdown-body')) return
      if (isScore) {
        const s=(node.getAttribute('data-record-score') || node.textContent).trim()
        if (/^\d{1,9}(?:\.\d{1,6})?$/.test(s)) scores.add(Number(s))
      } else {
        const v=verdict(node.getAttribute('data-record-status') || node.textContent)
        if(v) found.add(v)
      }
    }
    for (const node of document.querySelectorAll('[data-record-status],.record-status,:is(.record-header,main header,.record-info,.summary,.info-card) .status')) accept(node,false)
    for (const node of document.querySelectorAll('[data-record-score],.record-score,:is(.record-header,.record-info,.summary) .score')) accept(node,true)
    for (const label of document.querySelectorAll('main dt,main .label,main .field-name')) {
      const text=label.textContent.trim()
      if (/^(?:评测状态|评测结果|状态|Status)[:：]?$/i.test(text)) accept(label.nextElementSibling,false)
      if (/^(?:分数|得分|Score)[:：]?$/i.test(text)) accept(label.nextElementSibling,true)
    }
    return {verdict:found.size===1 ? [...found][0] : undefined, score:scores.size===1 ? [...scores][0] : null}
  }

  async function monitor() {
    if (!(await send({type:'watch',submissionId:record}))?.allowed) return
    const ctx=page()
    const row=ctx?.data.record
    if (!row || id(row.id)!==record || ctx.viewer!==id(row.user?.uid??row.uid)) return
    const pid=problem(row.problem?.pid??row.pid)
    const time=Number(row.submitTime??row.submittedAt)
    if (!pid || !Number.isSafeInteger(time) || time<=0) return
    const info={type:'result',viewer:ctx.viewer,uid:ctx.viewer,submissionId:record,
      problemKey:pid, submittedAt:time>=1e12 ? Math.floor(time/1000) : time}
    if (row.contest?.id || row.contestId) info.mode=row.isVirtual ? 'virtual' : 'contest'
    let last=''
    let timer
    const observer=new MutationObserver(()=>{
      if(!timer)timer=setTimeout(()=>{timer=undefined;read()},120)
    })
    function read() {
      if (!location.pathname.match(/^\/record\/(\d+)\/?$/) || location.pathname.split('/')[2]!==record) {
        observer.disconnect()
        return
      }
      const current=page()
      const r=current?.data.record
      if (!r || current.viewer!==info.uid || id(r.id)!==record || id(r.user?.uid??r.uid)!==info.uid) return
      const initial=verdict(r.status)
      const {verdict:rendered,score:shown}=visibleSummary()
      if (initial && initial!=='PENDING' && rendered && rendered!=='PENDING' && rendered!==initial) return
      const value=initial && initial!=='PENDING' ? initial : rendered || 'PENDING'
      if (value===last) return
      last=value
      const score=value==='PENDING' ? null : initial===value && Number.isFinite(r.score) ? r.score : shown
      send({...info,verdict:value,score}).then(result=>{
        if (result?.accepted && value!=='PENDING') observer.disconnect()
        if (!result?.accepted) last=''
      })
    }
    observer.observe(document.documentElement,{childList:true,subtree:true,characterData:true,attributes:true,attributeFilter:['data-record-status','class']})
    read()
    window.addEventListener('pagehide',()=>{observer.disconnect();clearTimeout(timer)},{once:true})
  }
  if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',monitor,{once:true})
  else monitor()
})()
