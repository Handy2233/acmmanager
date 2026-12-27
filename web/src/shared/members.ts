import { get, isMember, user } from '../api/client'
import type { Member } from '../api/types'

export async function memberList(signal: AbortSignal): Promise<Member[]> {
  if (isMember.value && user.value) return [user.value]
  return get<Member[]>('/members', signal)
}

export function memberName(members: Member[], id: string) {
  const person = members.find(m => m.id === id)
  return person ? `${person.displayName}（${person.code}）` : `队员 #${id}`
}

export function activeMembers(members: Member[]) {
  return members.filter(m => m.role === 'member' && !m.archived)
}

export function matchesMember(m: Member, text: string) {
  const keyword = text.trim().toLowerCase()
  return [m.code, m.displayName].some(item => item.toLowerCase().includes(keyword))
}
