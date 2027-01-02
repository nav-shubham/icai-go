<script lang="ts">
  import { login } from './api';

  interface Props {
    onSuccess: () => void;
  }

  let { onSuccess }: Props = $props();

  let username = $state('');
  let password = $state('');
  let error = $state('');
  let submitting = $state(false);
  let shaking = $state(false);

  async function handleSubmit(e: SubmitEvent) {
    e.preventDefault();
    submitting = true;
    error = '';
    shaking = false;
    try {
      await login(username, password);
      onSuccess();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Invalid credentials';
      submitting = false;
      shaking = true;
      setTimeout(() => {
        shaking = false;
      }, 420);
    }
  }
</script>

<main class="login-page">
  <div class={['login-card', { shake: shaking }]}>
    <div class="header">
      <div class="brand">
        <span class="brand-dot"></span>
        <span>ICAI Reader</span>
      </div>
      <p class="subtitle">Sign in to access your journal library</p>
    </div>

    <form onsubmit={handleSubmit}>
      <div class="form-group">
        <label for="username">Username</label>
        <input
          id="username"
          type="text"
          autocomplete="username"
          required
          placeholder="Username"
          bind:value={username}
        />
      </div>

      <div class="form-group">
        <label for="password">Password</label>
        <input
          id="password"
          type="password"
          autocomplete="current-password"
          required
          placeholder="Password"
          bind:value={password}
        />
      </div>

      <button type="submit" class="btn-login" disabled={submitting}>
        {submitting ? 'Signing in…' : 'Sign in'}
      </button>

      {#if error}
        <div class="error-message" role="alert">{error}</div>
      {/if}
    </form>
  </div>
</main>

<style>
  .login-page {
    background: var(--bg-base);
    color: var(--text);
    display: flex;
    align-items: center;
    justify-content: center;
    height: 100vh;
    width: 100%;
    padding: var(--s4);
  }

  .login-card {
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    padding: 28px 26px;
    width: min(360px, 100%);
    box-shadow: 0 16px 48px rgba(0, 0, 0, 0.45);
  }

  .header {
    margin-bottom: var(--s5);
  }

  .brand {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-size: 16px;
    font-weight: 600;
    letter-spacing: -0.015em;
    margin-bottom: 4px;
  }

  .brand-dot {
    width: 9px;
    height: 9px;
    border-radius: 2px;
    background: var(--accent);
  }

  .subtitle {
    font-size: 12.5px;
    color: var(--text-muted);
  }

  .form-group {
    margin-bottom: var(--s3);
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  label {
    font-size: 11px;
    font-weight: 500;
    color: var(--text-secondary);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  input {
    width: 100%;
    height: 34px;
    padding: 0 10px;
    background: var(--bg-base);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    font-size: 13px;
    color: var(--text);
  }

  input:focus {
    border-color: var(--accent);
    outline: none;
  }

  .btn-login {
    width: 100%;
    height: 34px;
    margin-top: var(--s2);
    background: var(--accent);
    color: #0b1114;
    border-radius: var(--radius-md);
    font-weight: 600;
    font-size: 13px;
    transition: filter 0.12s;
  }

  .btn-login:hover:not(:disabled) {
    filter: brightness(1.08);
  }

  .btn-login:disabled {
    opacity: 0.65;
    cursor: wait;
  }

  .error-message {
    color: var(--danger);
    background: var(--danger-dim);
    border: 1px solid rgba(248, 113, 113, 0.35);
    border-radius: var(--radius-sm);
    padding: 6px 10px;
    font-size: 12px;
    margin-top: var(--s3);
  }

  .shake {
    animation: shake 0.36s ease;
  }

  @keyframes shake {
    0%,
    100% {
      transform: translateX(0);
    }
    25%,
    75% {
      transform: translateX(-5px);
    }
    50% {
      transform: translateX(5px);
    }
  }
</style>
