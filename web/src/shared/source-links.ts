// These are navigation links only. Never use raw URLs or concatenate an
// unvalidated key: the platform and key can come from user-authored data.
interface Source {
  platform: string
  externalKey: string
}

const numeric = /^[1-9]\d{0,11}$/
const luoguProblem = /^P[1-9]\d{3,7}$/i
const cfProblem = /^([1-9]\d{0,4})([a-z]\d{0,2})$/i
const nowcoderProblem = /^([1-9]\d{0,11})\/([a-z]\d{0,2})$/i

export function contestUrl({platform,externalKey:key}: Source): string | undefined {
  if (!numeric.test(key)) return
  switch (platform) {
    case 'luogu': return `https://www.luogu.com.cn/contest/${key}`
    case 'nowcoder': return `https://ac.nowcoder.com/acm/contest/${key}`
    case 'codeforces': return `https://codeforces.com/contest/${key}`
    case 'vjudge': return `https://vjudge.net/contest/${key}`
  }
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
