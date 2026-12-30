// Keep external links out of API payloads. Both navigation and pasted
// contest links use the same canonical platform paths.
interface Source {
  platform: string
  externalKey: string
}

const numeric = /^[1-9]\d{0,11}$/
const luoguProblem = /^(?:[PBTU][1-9]\d{0,9}|CF[1-9]\d{0,9}[a-z]\d{0,2})$/i
const cfProblem = /^([1-9]\d{0,4})([a-z]\d{0,2})$/i
const nowcoderProblem = /^([1-9]\d{0,11})\/([a-z]\d{0,2})$/i

export function profileUrl({platform,externalKey:key}: Source) {
  if (platform === 'luogu' && numeric.test(key)) return `https://www.luogu.com.cn/user/${key}`
  if (platform === 'codeforces' && /^[a-z0-9_.-]{1,100}$/i.test(key) && !/^\.+$/.test(key)) {
    return `https://codeforces.com/profile/${key}`
  }
}

export function contestUrl({platform,externalKey:key}: Source): string | undefined {
  if (!numeric.test(key)) return
  switch (platform) {
    case 'luogu': return `https://www.luogu.com.cn/contest/${key}`
    case 'nowcoder': return `https://ac.nowcoder.com/acm/contest/${key}`
    case 'codeforces': return `https://codeforces.com/contest/${key}`
    case 'vjudge': return `https://vjudge.net/contest/${key}`
  }
}

// Accept local event IDs as before. For a pasted link, discard the query and
// fragment, then check the full origin and path against the selected platform.
export function contestKey(platform: string, input: string): string | undefined {
  const value = input.trim()
  if (!value.includes('://') && !/^(?:\/\/|[a-z][a-z\d+.\-]*:)/i.test(value)) return value
  const path = value.split(/[?#]/, 1)[0].replace(/\/$/, '')
  const page = platform === 'luogu' ? path.replace(/\/scoreboard$/, '') : path
  const key = page.slice(page.lastIndexOf('/') + 1)
  return contestUrl({ platform, externalKey: key }) === page ? key : undefined
}

export function problemUrl({platform,externalKey:key}: Source): string | undefined {
  if (platform === 'luogu' && luoguProblem.test(key)) {
    return `https://www.luogu.com.cn/problem/${key.toUpperCase()}`
  }
  if (platform === 'codeforces') {
    const parts = cfProblem.exec(key)
    if (parts) return `https://codeforces.com/problemset/problem/${parts[1]}/${parts[2].toUpperCase()}`
  }
  if (platform === 'nowcoder') {
    const parts = nowcoderProblem.exec(key)
    if (parts) return `https://ac.nowcoder.com/acm/contest/${parts[1]}/${parts[2].toUpperCase()}`
    if (numeric.test(key)) return `https://ac.nowcoder.com/acm/problem/${key}`
  }
  // VJudge and local labels alone cannot identify the original OJ problem.
}
