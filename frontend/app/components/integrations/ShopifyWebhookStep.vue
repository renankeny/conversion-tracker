<template>
  <div class="webhook-step">
    <div class="step-intro">
      <div class="intro-row">
        <span class="section-title">Webhook nativo da Shopify</span>
        <BaseBadge :variant="hasWebhookSecret ? 'success' : 'default'">
          {{ hasWebhookSecret ? 'Assinatura ativa' : 'Recomendado para Pix e Boleto' }}
        </BaseBadge>
      </div>
      <p class="section-desc">
        No painel da Shopify, acesse <strong>Configurações → Notificações → Webhooks</strong>, crie os eventos abaixo em formato <strong>JSON</strong> apontando para a URL gerada e salve o segredo de assinatura aqui.
      </p>
    </div>

    <div class="code-box">
      <div class="code-toolbar">
        <span class="code-title">URL do Webhook (formato JSON)</span>
        <BaseButton size="sm" variant="ghost" @click="emit('copy', webhookUrl, 'webhook')">
          <template #iconLeft>
            <Check v-if="copiedKey === 'webhook'" :size="13" />
            <Copy v-else :size="13" />
          </template>
          {{ copiedKey === 'webhook' ? 'Copiado' : 'Copiar' }}
        </BaseButton>
      </div>
      <pre class="code-pre"><code>{{ webhookUrl }}</code></pre>
    </div>

    <div class="topics-grid">
      <div v-for="topic in topics" :key="topic.code" class="topic-card">
        <div class="topic-head">
          <span class="topic-label">{{ topic.label }}</span>
          <code class="topic-code">{{ topic.code }}</code>
        </div>
        <p class="topic-desc">{{ topic.desc }}</p>
      </div>
    </div>

    <div class="secret-card">
      <div class="secret-head">
        <span class="section-label">Segredo de assinatura da Shopify (X-Shopify-Hmac-Sha256)</span>
        <span v-if="hasWebhookSecret && maskedSecret" class="masked-pill">{{ maskedSecret }}</span>
      </div>
      <p class="section-desc">
        Copie o código exibido no rodapé da tela de Webhooks da Shopify e cole abaixo para validar a autenticidade de cada pedido recebido.
      </p>
      <div class="secret-row">
        <BaseInput
          :model-value="secretInput"
          type="password"
          :placeholder="hasWebhookSecret ? 'Cole um novo segredo para substituir...' : 'Cole o segredo de assinatura da Shopify...'"
          :disabled="!canManagePixels || savingSecret"
          @update:model-value="emit('update:secretInput', String($event ?? ''))"
        />
        <BaseButton
          variant="primary"
          size="sm"
          :disabled="!canManagePixels || !secretInput.trim()"
          :loading="savingSecret"
          @click="emit('saveSecret')"
        >
          Salvar segredo
        </BaseButton>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Check, Copy } from 'lucide-vue-next'

interface Props {
  webhookUrl: string
  copiedKey: string
  hasWebhookSecret: boolean
  maskedSecret: string
  secretInput: string
  savingSecret: boolean
  canManagePixels: boolean
}

defineProps<Props>()

const emit = defineEmits<{
  'update:secretInput': [value: string]
  copy: [text: string, key: string]
  saveSecret: []
}>()

const topics = [
  { label: 'Pagamento do pedido', code: 'orders/paid', desc: 'Dispara Purchase automático quando Pix, Boleto ou cartão é pago.' },
  { label: 'Criação de pedido', code: 'orders/create', desc: 'Registra Pix e Boleto pendentes em Confirmação de Vendas.' },
  { label: 'Criação de reembolso', code: 'refunds/create', desc: 'Opcional. Registra reembolsos e cancelamentos automaticamente.' },
]
</script>

<style scoped>
.webhook-step { display: flex; flex-direction: column; gap: 0.9rem; }
.step-intro { display: flex; flex-direction: column; gap: 0.3rem; }
.intro-row, .secret-head { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; flex-wrap: wrap; }
.section-title { font-family: var(--font-heading); font-size: var(--fs-lg); font-weight: var(--fw-semibold); color: var(--text-strong); }
.section-label { font-family: var(--font-sans); font-size: var(--fs-xs); font-weight: var(--fw-semibold); text-transform: uppercase; letter-spacing: 0.05em; color: var(--text-3); }
.section-desc { font-family: var(--font-sans); font-size: var(--fs-base); color: var(--text-2); line-height: 1.45; margin: 0; }
.code-box { background: var(--surface-deep); border: 1px solid var(--border); border-radius: 10px; overflow: hidden; }
.code-toolbar { display: flex; align-items: center; justify-content: space-between; padding: 0.45rem 0.75rem; background: var(--surface-soft-2); border-bottom: 1px solid var(--border-soft); }
.code-title { font-family: var(--font-sans); font-size: var(--fs-sm); font-weight: var(--fw-medium); color: var(--text-2); }
.code-pre { margin: 0; padding: 0.75rem; font-family: var(--font-mono); font-size: var(--fs-sm); color: var(--text-1); line-height: 1.5; overflow-x: auto; }
.topics-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); gap: 0.65rem; }
.topic-card { padding: 0.75rem; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 10px; display: flex; flex-direction: column; gap: 0.3rem; }
.topic-head { display: flex; align-items: center; justify-content: space-between; gap: 0.4rem; flex-wrap: wrap; }
.topic-label { font-family: var(--font-sans); font-size: var(--fs-sm); font-weight: var(--fw-semibold); color: var(--text-strong); }
.topic-code { font-family: var(--font-mono); font-size: var(--fs-xs); color: var(--brand); background: var(--surface-deep); padding: 0.1rem 0.4rem; border-radius: 4px; }
.topic-desc { font-family: var(--font-sans); font-size: var(--fs-sm); color: var(--text-2); line-height: 1.4; margin: 0; }
.secret-card { display: flex; flex-direction: column; gap: 0.5rem; padding: 0.875rem; background: var(--surface-soft); border: 1px solid var(--border); border-radius: 10px; }
.secret-row { display: grid; grid-template-columns: 1fr auto; gap: 0.625rem; align-items: center; }
.masked-pill { font-family: var(--font-mono); font-size: var(--fs-xs); color: var(--success); background: var(--success-soft); padding: 0.15rem 0.5rem; border-radius: 6px; }
</style>
