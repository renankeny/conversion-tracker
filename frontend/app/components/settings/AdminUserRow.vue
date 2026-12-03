<template>
  <div class="user-row" :class="{ 'is-paused': isPaused }">
    <div class="user-info">
      <div class="user-title-row">
        <span class="user-email">{{ admin.name || admin.email }}</span>
        <BaseBadge variant="info">{{ admin.role }}</BaseBadge>
        <BaseBadge v-if="isPaused" variant="danger">Pausado</BaseBadge>
      </div>
      <span class="user-meta">ID #{{ admin.id }} · {{ admin.email }} · criado {{ createdLabel }}</span>
      <span class="user-companies">{{ accountsSummary }}</span>
      <span v-if="isPaused && admin.pause_reason" class="user-pause-reason">
        Motivo da pausa: {{ admin.pause_reason }}
      </span>
      <span v-if="admin.role === 'employee' && admin.permissions?.edit_pixels" class="user-meta text-success">
        ↳ Pode editar pixels
      </span>
    </div>

    <div v-if="!isSelf" class="row-actions">
      <BaseButton
        v-if="canTogglePause"
        :variant="isPaused ? 'primary' : 'outline'"
        size="sm"
        @click="$emit('toggle-status', admin)"
      >
        <PauseCircle v-if="!isPaused" :size="14" class="text-warning" />
        <PlayCircle v-if="isPaused" :size="14" />
        <span>{{ isPaused ? 'Reativar' : 'Pausar' }}</span>
      </BaseButton>
      <BaseButton variant="outline" size="sm" @click="$emit('edit', admin)">Editar</BaseButton>
      <BaseButton variant="ghost" size="sm" @click="$emit('delete', admin)">
        <span class="text-danger">Remover</span>
      </BaseButton>
    </div>

    <BaseBadge v-if="isSelf" variant="info">Você</BaseBadge>
  </div>
</template>

<script setup lang="ts">
import { PauseCircle, PlayCircle } from 'lucide-vue-next'
import type { AdminUser } from '#shared/types'

const props = defineProps<{
  admin: AdminUser
  isSelf: boolean
  createdLabel: string
  accountsSummary: string
}>()

defineEmits<{
  edit: [admin: AdminUser]
  'toggle-status': [admin: AdminUser]
  delete: [admin: AdminUser]
}>()

const isPaused = computed(() => props.admin.enabled === false)
const canTogglePause = computed(() => props.admin.role !== 'superadmin' && props.admin.role !== 'owner')
</script>

<style scoped>
.user-row { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 0.75rem; padding: 0.75rem 1rem; border: 1px solid var(--border-soft); border-radius: 10px; background: var(--surface-soft-2); transition: opacity 0.15s ease; }
.user-row.is-paused { opacity: 0.78; border-color: var(--danger-soft); }
.user-info { display: flex; flex-direction: column; gap: 0.15rem; }
.user-title-row { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }
.user-email { font-weight: var(--fw-semibold); color: var(--text-1); font-size: var(--fs-md); }
.user-meta { font-size: var(--fs-sm); color: var(--text-3); }
.user-companies { font-size: var(--fs-xs); color: var(--text-2); font-weight: var(--fw-medium); }
.user-pause-reason { font-size: var(--fs-xs); color: var(--danger); font-weight: var(--fw-medium); }
.row-actions { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }
.text-danger { color: var(--danger); }
.text-warning { color: var(--warning); }
.text-success { color: var(--success); font-size: var(--fs-sm); display: block; }
</style>
