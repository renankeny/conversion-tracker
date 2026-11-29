<template>
  <BaseModal
    v-model="isOpen"
    title="Reembolsos e estornos"
    :description="modalDescription"
    size="lg"
  >
    <div class="refund-summary-strip">
      <div class="summary-tile is-danger">
        <span class="summary-label">Total estornado</span>
        <strong class="summary-value" :class="{ 'is-blurred': blurred }">{{ formatMoney(totalAmount, currency) }}</strong>
      </div>
      <div class="summary-tile">
        <span class="summary-label">Reembolsos</span>
        <strong class="summary-value">{{ refundOnlyCount }}</strong>
      </div>
      <div class="summary-tile" :class="{ 'is-danger': chargebackCount > 0 }">
        <span class="summary-label">Chargebacks</span>
        <strong class="summary-value">{{ chargebackCount }}</strong>
      </div>
    </div>

    <div v-if="loading" class="state-box">
      <Loader2 :size="20" class="spin-icon" />
      <span>Carregando reembolsos do período...</span>
    </div>

    <div v-else-if="error" class="error-box">
      <p class="error-text">{{ error }}</p>
      <BaseButton variant="outline" size="sm" @click="$emit('retry')">
        <RefreshCw :size="13" />
        <span>Tentar novamente</span>
      </BaseButton>
    </div>

    <div v-else-if="!items.length" class="state-box">
      <RotateCcw :size="22" class="empty-icon" />
      <span>Nenhum reembolso ou chargeback registrado neste período.</span>
    </div>

    <div v-else class="refund-list">
      <div v-for="item in items" :key="item.id" class="refund-row">
        <div class="refund-avatar" :class="item.refund_type === 'chargeback' ? 'is-chargeback' : 'is-refund'">
          {{ initialsOf(item.customer_name) }}
        </div>

        <div class="refund-main">
          <div class="refund-top">
            <span class="refund-customer">{{ displayCustomer(item) }}</span>
            <BaseBadge :variant="item.refund_type === 'chargeback' ? 'danger' : 'warning'">
              {{ item.refund_type === 'chargeback' ? 'Chargeback' : 'Reembolso' }}
            </BaseBadge>
          </div>

          <div class="refund-meta">
            <span v-if="item.product_name" class="meta-item">{{ item.product_name }}</span>
            <span v-if="item.product_name && item.gateway" class="meta-sep">·</span>
            <span v-if="item.gateway" class="meta-item is-gateway">{{ formatGateway(item.gateway) }}</span>
            <span v-if="item.order_id" class="meta-sep">·</span>
            <span v-if="item.order_id" class="meta-order" :title="item.order_id">#{{ shortOrder(item.order_id) }}</span>
          </div>

          <div v-if="!publicMode && (item.customer_email || item.customer_phone)" class="refund-contact">
            <span v-if="item.customer_email">{{ item.customer_email }}</span>
            <span v-if="item.customer_email && item.customer_phone" class="meta-sep">·</span>
            <span v-if="item.customer_phone">{{ item.customer_phone }}</span>
          </div>
        </div>

        <div class="refund-right">
          <strong class="refund-amount" :class="{ 'is-blurred': blurred }">
            {{ formatMoney(item.amount, item.currency || currency) }}
          </strong>
          <span class="refund-date">{{ formatDateTime(item.refunded_at) }}</span>
        </div>
      </div>
    </div>

    <template #footer>
      <span v-if="!loading && items.length" class="footer-meta">
        {{ items.length }} {{ items.length === 1 ? 'registro exibido' : 'registros exibidos' }}
      </span>
      <BaseButton variant="outline" size="sm" @click="isOpen = false">Fechar</BaseButton>
    </template>
  </BaseModal>
</template>

<script setup lang="ts">
import { Loader2, RefreshCw, RotateCcw } from 'lucide-vue-next'
import BaseModal from '~/components/BaseModal.vue'
import BaseBadge from '~/components/BaseBadge.vue'
import BaseButton from '~/components/BaseButton.vue'
import { formatMoney } from '~/utils/dashboardCardDetails'
import type { DashboardRefundItem } from '#shared/types'

interface Props {
  modelValue: boolean
  currency?: string
  blurred?: boolean
  periodLabel?: string
  items: DashboardRefundItem[]
  loading?: boolean
  error?: string | null
  publicMode?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  currency: 'BRL',
  blurred: false,
  periodLabel: '',
  loading: false,
  error: null,
  publicMode: false,
})

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  retry: []
}>()

const isOpen = computed({
  get: () => props.modelValue,
  set: (v: boolean) => emit('update:modelValue', v),
})

const modalDescription = computed(() =>
  props.periodLabel
    ? `Pedidos reembolsados ou contestados no período (${props.periodLabel}).`
    : 'Pedidos reembolsados ou contestados no período filtrado.',
)

const totalAmount = computed(() => props.items.reduce((acc, it) => acc + (Number(it.amount) || 0), 0))
const chargebackCount = computed(() => props.items.filter((it) => it.refund_type === 'chargeback').length)
const refundOnlyCount = computed(() => props.items.length - chargebackCount.value)

const GATEWAY_LABELS: Record<string, string> = {
  hotmart: 'Hotmart', kiwify: 'Kiwify', cakto: 'Cakto', cartpanda: 'Cartpanda',
  yampi: 'Yampi', shopify: 'Shopify', nuvemshop: 'Nuvemshop', tray: 'Tray',
  kirvano: 'Kirvano', eduzz: 'Eduzz', monetizze: 'Monetizze', braip: 'Braip',
  perfectpay: 'PerfectPay', ticto: 'Ticto', greenn: 'Greenn', lastlink: 'Lastlink',
  hubla: 'Hubla', guru: 'Guru', pepper: 'Pepper', appmax: 'Appmax',
  doppus: 'Doppus', vega: 'Vega', pagtrust: 'PagTrust', onixpay: 'OnixPay',
  lowify: 'Lowify', kirvano_webhook: 'Kirvano',
}

const formatGateway = (gw: string): string => {
  const key = (gw || '').trim().toLowerCase()
  if (!key) return ''
  return GATEWAY_LABELS[key] || key.charAt(0).toUpperCase() + key.slice(1)
}

const displayCustomer = (it: DashboardRefundItem): string => {
  const name = (it.customer_name || '').trim()
  if (name) return name
  if (!props.publicMode && it.customer_email) return it.customer_email
  return 'Cliente não identificado'
}

const initialsOf = (name: string): string => {
  const parts = (name || '').trim().split(/\s+/).filter(Boolean)
  if (!parts.length) return 'R'
  if (parts.length === 1) return parts[0]!.slice(0, 2).toUpperCase()
  return `${parts[0]![0]}${parts[parts.length - 1]![0]}`.toUpperCase()
}

const shortOrder = (orderId: string): string =>
  orderId.length > 18 ? `${orderId.slice(0, 8)}...${orderId.slice(-6)}` : orderId

const formatDateTime = (iso: string): string => {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return new Intl.DateTimeFormat('pt-BR', {
    timeZone: 'America/Sao_Paulo',
    day: '2-digit',
    month: '2-digit',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  }).format(d)
}
</script>

<style scoped>
.refund-summary-strip { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 0.625rem; margin-bottom: 1rem; }
.summary-tile { display: flex; flex-direction: column; gap: 0.2rem; padding: 0.7rem 0.85rem; border-radius: 10px; background: var(--surface-deep); border: 1px solid var(--border-soft); }
.summary-tile.is-danger { border-color: var(--danger-border); background: var(--danger-soft); }
.summary-label { font-size: var(--fs-2xs); font-weight: var(--fw-semibold); color: var(--text-3); text-transform: uppercase; letter-spacing: 0.04em; }
.summary-value { font-family: var(--font-heading); font-size: var(--fs-xl); font-weight: var(--fw-bold); color: var(--text-strong); transition: filter 0.2s ease; }
.summary-tile.is-danger .summary-value { color: var(--danger); }
.is-blurred { filter: blur(6px); user-select: none; }

.state-box { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 0.6rem; padding: 2.25rem 1rem; text-align: center; color: var(--text-3); font-size: var(--fs-base); }
.empty-icon { opacity: 0.6; }
.spin-icon { animation: spin 0.9s linear infinite; color: var(--brand); }
@keyframes spin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }

.error-box { display: flex; align-items: center; justify-content: space-between; gap: 0.75rem; flex-wrap: wrap; padding: 0.85rem 1rem; border-radius: 10px; background: var(--danger-soft); border: 1px solid var(--danger-border); }
.error-text { margin: 0; font-size: var(--fs-base); color: var(--danger); }

.refund-list { display: flex; flex-direction: column; gap: 0.5rem; max-height: 52vh; overflow-y: auto; padding-right: 0.2rem; }
.refund-row { display: flex; align-items: center; gap: 0.75rem; padding: 0.7rem 0.85rem; border-radius: 10px; background: var(--surface-deep); border: 1px solid var(--border-soft); transition: border-color 0.15s ease; }
.refund-row:hover { border-color: var(--border); }
.refund-avatar { width: 34px; height: 34px; border-radius: 999px; display: flex; align-items: center; justify-content: center; font-size: var(--fs-xs); font-weight: var(--fw-bold); flex-shrink: 0; }
.refund-avatar.is-refund { background: var(--warning-soft); color: var(--warning); border: 1px solid var(--warning-border); }
.refund-avatar.is-chargeback { background: var(--danger-soft); color: var(--danger); border: 1px solid var(--danger-border); }

.refund-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 0.2rem; }
.refund-top { display: flex; align-items: center; gap: 0.45rem; flex-wrap: wrap; }
.refund-customer { font-size: var(--fs-md); font-weight: var(--fw-semibold); color: var(--text-strong); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 260px; }
.refund-meta { display: flex; align-items: center; gap: 0.32rem; flex-wrap: wrap; font-size: var(--fs-xs); color: var(--text-2); }
.meta-item.is-gateway { color: var(--text-1); font-weight: var(--fw-medium); }
.meta-order { font-family: var(--font-mono); color: var(--text-3); }
.meta-sep { color: var(--text-3); opacity: 0.55; }
.refund-contact { display: flex; align-items: center; gap: 0.32rem; flex-wrap: wrap; font-size: var(--fs-xs); color: var(--text-3); }

.refund-right { display: flex; flex-direction: column; align-items: flex-end; gap: 0.18rem; flex-shrink: 0; text-align: right; }
.refund-amount { font-family: var(--font-mono); font-size: var(--fs-md); font-weight: var(--fw-bold); color: var(--danger); transition: filter 0.2s ease; }
.refund-date { font-size: var(--fs-2xs); color: var(--text-3); white-space: nowrap; }
.footer-meta { margin-right: auto; font-size: var(--fs-xs); color: var(--text-3); }

@media (max-width: 600px) {
  .refund-summary-strip { grid-template-columns: 1fr; }
  .refund-row { align-items: flex-start; flex-wrap: wrap; }
  .refund-right { width: 100%; flex-direction: row; justify-content: space-between; align-items: center; padding-top: 0.35rem; border-top: 1px solid var(--border-soft); }
}
</style>
