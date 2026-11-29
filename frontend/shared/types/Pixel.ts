export interface PageRule {
  page: string
  event: string
  value?: number
  currency?: string
}

export interface FormMappings {
  email: string[]
  phone: string[]
  first_name: string[]
  last_name: string[]
}

export interface TrackerConfig {
  product_value: number[]
  product_currency: string
  product_checkout: string

  auto_page_view: boolean
  auto_checkout_buttons: boolean
  auto_form_scraping: boolean
  auto_form_lead: boolean
  whatsapp_protocol: boolean
  whatsapp_lead: boolean
  /** Evento disparado no clique do WhatsApp quando whatsapp_lead=true: "Lead" ou "Contact". */
  whatsapp_lead_event: string
  send_scrolls: boolean
  send_timer_1min: boolean
  send_view_video: boolean

  page_rules: PageRule[]
  form_mappings: FormMappings
  meta_init_pixel_id: string
  utm_origin_param: string
  /** Quando true (padrão), Pix/Boleto gerado na Tray vai como AddPaymentInfo para Confirmação de Vendas. */
  tray_pix_as_pending?: boolean
  /** Quando true (padrão), Pix/Boleto gerado na Nuvemshop vai como AddPaymentInfo para Confirmação de Vendas. */
  nuvemshop_pix_as_pending?: boolean
  /** Quando true (padrão), Pix/Boleto gerado na Shopify vai como AddPaymentInfo para Confirmação de Vendas. */
  shopify_pix_as_pending?: boolean
}

export type SalesGoalType = 'revenue' | 'count'

export interface PublicSalesGoal {
  enabled: boolean
  type: SalesGoalType
  target: number
  months?: Record<string, number>
}

export interface DashboardConfig {
  enabled_cards: string[]
  card_order: string[]
  enabled_funnel_events: string[]
  funnel_order: string[]
  event_labels: Record<string, string>
  public_show_crm?: boolean
  public_allow_crm_edit?: boolean
  public_show_conversations?: boolean
  public_show_sales_goal?: boolean
}

export interface Pixel {
  id: number
  name: string
  label: string
  /** Token opaco de 32 chars hex usado no snippet HTML no lugar do name. */
  public_token: string
  pixel_ids: string[]
  access_tokens: string[]
  test_codes: string[]
  domains: string[]
  tracking_host?: string
  tracker_config: TrackerConfig
  enabled: boolean
  account_id: number
  pixel_count: number

  /** Config da dashboard web por pixel. */
  dashboard_config?: DashboardConfig
  /** Token do link público somente leitura. Vazio = link não gerado. */
  dashboard_share_token?: string

  // TikTok Events API (opcional)
  tiktok_pixel_ids: string[]
  tiktok_access_tokens: string[]
  tiktok_test_codes: string[]
  tiktok_pixel_count: number

  google_ads_account_id?: number | null
  google_ads_customer_id?: string
  google_ads_customer_name?: string
  google_ads_login_customer_id?: string
  meta_account_id?: number | null
  meta_ad_account_id?: string

  ga4_measurement_id?: string
  ga4_api_secret?: string

  /** Agrupamento de Conversões (Order Bump & Upsell) */
  aggregation_enabled?: boolean
  aggregation_window_minutes?: number

  /** Meta de Vendas por Pixel */
  sales_goal_enabled?: boolean
  sales_goal_type?: SalesGoalType
  sales_goal_target?: number
  sales_goal_months?: Record<string, number>

  /** Custos operacionais por Pixel (Lucro Líquido em /campanhas) */
  gateway_fee_pct?: number
  gateway_fixed_fee?: number
  tax_pct?: number
  product_cost?: number

  created_at: string
  updated_at: string
}

export interface PixelInput {
  name: string
  label?: string
  pixel_ids?: string[]
  access_tokens?: string[]
  test_codes?: string[]
  domains?: string[]
  tracking_host?: string
  tracker_config?: TrackerConfig
  enabled?: boolean
  account_id?: number

  tiktok_pixel_ids?: string[]
  tiktok_access_tokens?: string[]
  tiktok_test_codes?: string[]

  /** Vínculo a uma conta Google Ads. 0 ou null desfaz o vínculo. */
  google_ads_account_id?: number | null
  google_ads_customer_id?: string
  google_ads_customer_name?: string
  google_ads_login_customer_id?: string
  /** Vínculo opcional a uma conta Meta Ads OAuth. 0 ou null desfaz o vínculo. */
  meta_account_id?: number | null
  meta_ad_account_id?: string

  ga4_measurement_id?: string
  ga4_api_secret?: string

  aggregation_enabled?: boolean
  aggregation_window_minutes?: number

  sales_goal_enabled?: boolean
  sales_goal_type?: SalesGoalType
  sales_goal_target?: number
  sales_goal_months?: Record<string, number>
  public_show_sales_goal?: boolean
}

export type CreatePixelInput = PixelInput
export type UpdatePixelInput = Partial<PixelInput>

export interface PixelsListResponse {
  data: Pixel[]
}

export interface PixelDefaults {
  tracker_config: TrackerConfig
}

export interface TestEventInput {
  event_name?: string
  email?: string
  phone?: string
  first_name?: string
  last_name?: string
  value?: number
  currency?: string
  channel?: 'meta' | 'tiktok' | 'all'
  test_event_code?: string
}

export interface TestEventPixelResult {
  channel?: 'meta' | 'tiktok'
  pixel_id: string
  status_code: number
  used_test_code?: boolean
  response?: string
  error?: string
}

export interface TestEventResponse {
  event_id: string
  event_name: string
  channel?: 'meta' | 'tiktok' | 'all'
  results: TestEventPixelResult[]
}
