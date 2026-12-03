export interface AdminUser {
  id: number
  email: string
  name?: string
  phone?: string
  // Multi-tenant: 'owner' tem acesso global, 'member' apenas à própria account_id.
  role?: string
  account_id?: number | null
  account_ids?: number[]
  parent_id?: number | null
  enabled?: boolean
  paused_at?: string | null
  pause_reason?: string
  permissions?: Record<string, unknown>
  preferences?: Record<string, unknown>
  created_at?: string
  updated_at?: string
}

export interface LoginRequest {
  email: string
  password: string
  remember_me?: boolean
}

export interface LoginResponse {
  access_token: string
  user: AdminUser
}

export interface AuthState {
  user: AdminUser | null
  token: string | null
  isAuthenticated: boolean
}

export interface AccessSuspendedState {
  active: boolean
  scope: 'user' | 'account'
  account_id?: number
  account_name?: string
  reason?: string
  title: string
  message: string
}
