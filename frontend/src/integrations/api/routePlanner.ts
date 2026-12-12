import type { Connection } from '../types'
import { base, request } from './client'

// The shop's route planner (backend api/routeplanner): connect checks the
// key before saving it; test checks it again and updates the status.
export function connectOpenRouteService(token: string, apiKey: string): Promise<Connection> {
  return request<Connection>(`${base()}/openrouteservice/connect`, { method: 'POST', body: JSON.stringify({ api_key: apiKey }) }, token)
}

export function testOpenRouteService(token: string, id: string): Promise<Connection> {
  return request<Connection>(`${base()}/openrouteservice/connections/${encodeURIComponent(id)}/test`, { method: 'POST' }, token)
}
