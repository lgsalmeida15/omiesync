<template>
  <button
    :type="type"
    :disabled="disabled || loading"
    :class="['app-btn', `app-btn--${variant}`, { 'app-btn--loading': loading, 'app-btn--sm': size === 'sm' }]"
    v-bind="$attrs"
  >
    <AppSpinner v-if="loading" size="sm" />
    <slot v-else />
  </button>
</template>

<script setup lang="ts">
import AppSpinner from './AppSpinner.vue'

withDefaults(defineProps<{
  variant?: 'primary' | 'secondary' | 'danger' | 'ghost'
  type?:    'button' | 'submit' | 'reset'
  loading?: boolean
  disabled?: boolean
  size?:    'sm' | 'md'
}>(), { variant: 'primary', type: 'button', loading: false, disabled: false, size: 'md' })
</script>

<style scoped>
/*
 * Mesmas medidas das classes .btn-* de assets/main.css.
 *
 * Os dois conjuntos convivem porque as telas usam as classes e este componente
 * usa .app-btn--*; se divergirem, a mesma acao aparece com duas aparencias na
 * mesma pagina. Qualquer ajuste aqui vai junto com o de la.
 */
.app-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  height: 32px;
  padding: 0 14px;
  border-radius: var(--r-sm);
  font-family: var(--font-body);
  font-size: var(--fs-sm);
  font-weight: 600;
  cursor: pointer;
  transition: var(--transition);
  border: 1px solid transparent;
  white-space: nowrap;
  outline: none;
}

.app-btn--sm { height: 28px; padding: 0 10px; font-size: var(--fs-xs); }

.app-btn--primary {
  background: var(--primary);
  color: var(--text-oncolor);
  box-shadow: 0 2px 0 var(--depth-primary);
}
.app-btn--primary:hover:not(:disabled) { background: var(--primary-hover); }

.app-btn--secondary {
  background: var(--surface);
  color: var(--text);
  border-color: var(--border-strong);
  box-shadow: 0 2px 0 var(--depth);
}
.app-btn--secondary:hover:not(:disabled) { border-color: var(--primary); color: var(--primary); }

.app-btn--danger {
  background: var(--danger-weak);
  color: var(--danger);
  border-color: var(--danger-weak);
  box-shadow: 0 2px 0 var(--depth);
}
.app-btn--danger:hover:not(:disabled) { border-color: var(--danger); }

.app-btn--ghost {
  background: var(--surface-2);
  color: var(--text-muted);
  border-color: var(--border-strong);
  box-shadow: 0 2px 0 var(--depth);
}
.app-btn--ghost:hover:not(:disabled) { color: var(--primary); border-color: var(--primary); }

/* A tecla afunda: o deslocamento de 2px so convence com a sombra sumindo. */
.app-btn:active:not(:disabled) { transform: translateY(2px); box-shadow: none; }

.app-btn:disabled,
.app-btn--loading {
  opacity: 0.45;
  cursor: not-allowed;
  pointer-events: none;
  box-shadow: none;
}
</style>
