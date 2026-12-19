export interface Group {
  id: string
  tenant_id: string
  name: string
  description: string
  created_at: string
  updated_at: string
}

export interface CreateGroupPayload {
  name: string
  description?: string
}

export interface UpdateGroupPayload {
  name: string
  description?: string
}

export interface AddMemberPayload {
  user_id: string
}

export interface AssignPermissionPayload {
  rule: string
}

export interface MembersResponse {
  members: string[]
}

export interface PermissionsResponse {
  permissions: string[]
}

// A rule an owner can grant a group (GET /iam/permission-rules): exactly
// the rules the API's role guard checks, with the writes each allows
// ("METHOD /api/v1/path"; none for a rule an action checks itself).
export interface PermissionRule {
  rule: string
  routes: string[]
}

export interface PermissionRulesResponse {
  rules: PermissionRule[]
  // Rules not offered because only owners and admins may make the writes
  // they name; a group's old grant of one grants nothing.
  owner_only: string[]
}

// UserActivity mirrors oms's SalesOrderActivity -- the same log, sliced by
// acting user instead of by order (no per-user detail page existed before
// this, so it surfaces here as a Users page side panel).
export interface UserActivity {
  id: string
  sales_order_id: string
  user_id: string
  activity_type: string
  summary: string
  metadata: Record<string, unknown>
  created_at: string
}

export interface UserActivitiesResponse {
  activities: UserActivity[]
}

export interface APIError {
  code: string
  message: string
}

export interface APIResponse<T> {
  data: T | null
  error: APIError | null
}
