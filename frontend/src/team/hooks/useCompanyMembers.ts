import i18next from 'i18next'
import { useState, useEffect, useCallback } from 'react'
import type { CompanyMember, MemberRole } from '../types'
import * as api from '../api'
import { apiErrorText } from '../../api/apiErrorText'
import { revokeUserDevices } from '../../devices/api'

interface UseCompanyMembersState {
  members: CompanyMember[]
  loading: boolean
  error: string | null
}

interface UseCompanyMembersActions {
  refresh: () => void
  updateRole: (membershipId: string, role: MemberRole) => Promise<void>
  remove: (membershipId: string) => Promise<void>
}

export function useCompanyMembers(token: string): UseCompanyMembersState & UseCompanyMembersActions {
  const [members, setMembers] = useState<CompanyMember[]>([])
  // true from the first render when a load is coming -- see useConnections.
  const [loading, setLoading] = useState(Boolean(token))
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    if (!token) return
    setLoading(true)
    setError(null)
    try {
      setMembers(await api.listMembers(token))
    } catch (e) {
      setError(apiErrorText(e) ?? i18next.t('iam:unknownError'))
    } finally {
      setLoading(false)
    }
  }, [token])

  useEffect(() => { load() }, [load])

  // Users live in lm2, so a phone keeps the role it signed in with: once
  // lm2 confirmed a role change or a removal (a failed lm2 call throws
  // first and revokes nothing), every phone of the user is signed out and
  // must sign in again.
  const signOutPhones = useCallback(async (membershipId: string) => {
    const member = members.find(m => m.membership_id === membershipId)
    if (!member) return
    try {
      await revokeUserDevices(token, member.user_id)
    } catch (e) {
      throw new Error(i18next.t('devices:revokeUserFailed', { error: apiErrorText(e) ?? '' }))
    }
  }, [token, members])

  const updateRole = useCallback(async (membershipId: string, role: MemberRole) => {
    await api.updateMemberRole(token, membershipId, role)
    try {
      await signOutPhones(membershipId)
    } finally {
      await load()
    }
  }, [token, load, signOutPhones])

  const remove = useCallback(async (membershipId: string) => {
    await api.removeMember(token, membershipId)
    try {
      await signOutPhones(membershipId)
    } finally {
      await load()
    }
  }, [token, load, signOutPhones])

  return { members, loading, error, refresh: load, updateRole, remove }
}
