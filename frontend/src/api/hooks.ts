// TanStack Query hooks over the endpoint functions.
import { useQuery } from '@tanstack/react-query'
import {
  fetchAlerts, fetchAlertDetail, fetchIncidents, fetchIncidentDetail,
  fetchUsers, fetchAudit, verifyAudit,
  fetchPlaybooks, fetchExecutions, fetchExecutionDetail,
  fetchNodeTypes, fetchIntegrations, fetchCredentials, fetchApprovals,
  type AlertFilter, type IncidentFilter, type AuditRow,
  type ExecutionFilter,
} from './endpoints'
import type { Paged } from './types'
import type { Alert } from '../mock/types'

export function useAlerts(f: AlertFilter) {
  return useQuery({
    queryKey: ['alerts', f],
    queryFn: () => fetchAlerts(f),
    placeholderData: (prev) => prev,
  })
}

export function useAlertDetail(id?: string) {
  return useQuery({
    queryKey: ['alert', id],
    queryFn: () => fetchAlertDetail(id!),
    enabled: !!id,
  })
}

export function useAlertSources() {
  return useQuery({
    queryKey: ['alert-sources'],
    queryFn: async () => {
      const res = await fetchAlerts({ limit: 200 })
      return [...new Set(res.items.map((a: Alert) => a.source))]
    },
    staleTime: 5 * 60_000,
  })
}

export function useIncidents(f: IncidentFilter) {
  return useQuery({
    queryKey: ['incidents', f],
    queryFn: () => fetchIncidents(f),
    placeholderData: (prev) => prev,
  })
}

export function useIncidentDetail(id?: string) {
  return useQuery({
    queryKey: ['incident', id],
    queryFn: () => fetchIncidentDetail(id!),
    enabled: !!id,
  })
}

export function useUsers() {
  return useQuery({
    queryKey: ['users'],
    queryFn: fetchUsers,
    staleTime: 5 * 60_000,
  })
}

export function useAudit(limit = 50, enabled = true) {
  return useQuery({
    queryKey: ['audit', limit],
    queryFn: () => fetchAudit(limit),
    enabled,
  })
}

export function useAuditVerify(enabled = true) {
  return useQuery({
    queryKey: ['audit-verify'],
    queryFn: verifyAudit,
    enabled,
    refetchInterval: 30_000,
  })
}

export function usePlaybooks() {
  return useQuery({
    queryKey: ['playbooks'],
    queryFn: fetchPlaybooks,
  })
}

export function useNodeTypes() {
  return useQuery({
    queryKey: ['node-types'],
    queryFn: fetchNodeTypes,
    staleTime: 10 * 60_000,
  })
}

export function useExecutions(f: ExecutionFilter, poll = false) {
  return useQuery({
    queryKey: ['executions', f],
    queryFn: () => fetchExecutions(f),
    refetchInterval: poll ? 2_500 : false,
    placeholderData: (prev) => prev,
  })
}

export function useExecutionDetail(id?: string, poll = false) {
  return useQuery({
    queryKey: ['execution', id],
    queryFn: () => fetchExecutionDetail(id!),
    enabled: !!id,
    refetchInterval: poll ? 2_000 : false,
  })
}

export function useIntegrations(poll = true) {
  return useQuery({
    queryKey: ['integrations'],
    queryFn: fetchIntegrations,
    refetchInterval: poll ? 15_000 : false,
  })
}

export function useCredentials() {
  return useQuery({
    queryKey: ['credentials'],
    queryFn: fetchCredentials,
  })
}

export function useApprovals(state = 'pending', poll = true) {
  return useQuery({
    queryKey: ['approvals', state],
    queryFn: () => fetchApprovals(state),
    refetchInterval: poll ? 10_000 : false,
  })
}

export type { Paged, AuditRow }
