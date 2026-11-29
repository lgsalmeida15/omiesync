/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,ts,js}'],
  darkMode: ['class', '[data-theme="dark"]'],
  theme: {
    extend: {
      /*
       * Tudo aqui aponta para as variáveis de tokens.css — o Tailwind deixa de
       * ser uma segunda fonte de verdade de cor. O bloco anterior tinha 17 hex
       * fixos (dark-bg, light-card, accent...) e NENHUM deles era usado em
       * lugar algum: era paleta duplicada que só podia divergir com o tempo.
       */
      /*
       * Uma família só, a mesma de --font-body.
       *
       * Aqui havia Inter e Space Grotesk, nenhuma das duas carregada em lugar
       * nenhum do projeto: todo `font-sans`, `font-display` ou `font-mono` em
       * uso caía calado no fallback system-ui. A família real é a Geist,
       * auto-hospedada e importada em main.ts.
       */
      fontFamily: {
        sans:    ['var(--font-body)'],
        display: ['var(--font-body)'],
        mono:    ['var(--font-body)'],
      },
      colors: {
        surface:  'var(--surface)',
        'surface-2': 'var(--surface-2)',
        primary:  'var(--primary)',
        accent:   'var(--accent)',
        success:  'var(--success)',
        warning:  'var(--warning)',
        danger:   'var(--danger)',
        info:     'var(--info)',
        'text-main':   'var(--text)',
        'text-muted':  'var(--text-muted)',
        'text-dim':    'var(--text-dim)',
        'border-token':        'var(--border)',
        'border-token-strong': 'var(--border-strong)',
        // Texto sobre fundo colorido (botão primário). Separado de `surface`
        // porque `text-white` e `bg-white` precisavam de valores diferentes:
        // um é contraste sobre cor, o outro é fundo de cartão.
        oncolor:  'var(--text-oncolor)',
        // Estados de hover. Sem eles o hover: colapsaria na mesma cor da base e
        // o botão deixaria de responder ao ponteiro.
        'primary-hover': 'var(--primary-hover)',
        'warning-fill':  'var(--warning-fill)',
        'danger-fill':   'var(--danger-fill)',
        overlay:  'var(--overlay)',
        'success-weak': 'var(--success-weak)',
        'warning-weak': 'var(--warning-weak)',
        'danger-weak':  'var(--danger-weak)',
        'primary-weak': 'var(--primary-weak)',
      },
      borderRadius: {
        card: 'var(--r)',
        item: 'var(--r-xs)',
        control: 'var(--r-sm)',
      },
      boxShadow: {
        card: 'var(--shadow-md)',
      },
    },
  },
  plugins: [],
}
