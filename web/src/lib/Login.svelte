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
      <div class="logo">📚</div>
      <h1 class="title">Library Gate</h1>
      <p class="subtitle">Please authenticate to access the journals</p>
    </div>

    <form onsubmit={handleSubmit}>
      <div class="form-group">
        <label for="username">Username</label>
        <input
          id="username"
          type="text"
          autocomplete="username"
          required
          placeholder="Enter username"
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
          placeholder="Enter password"
          bind:value={password}
        />
      </div>

      <button type="submit" class="btn-login" disabled={submitting}>
        {submitting ? 'Authenticating...' : 'Authenticate'}
      </button>

      <div class="error-message" role="alert">{error}</div>
    </form>
  </div>
</main>

<style>
  .login-page {
    background-color: var(--bg-deep);
    color: var(--text-primary);
    display: flex;
    align-items: center;
    justify-content: center;
    height: 100vh;
    width: 100%;
    position: relative;
    overflow: hidden;
  }

  .login-page::before,
  .login-page::after {
    content: '';
    position: absolute;
    width: 320px;
    height: 320px;
    border-radius: 50%;
    filter: blur(120px);
    opacity: 0.16;
    pointer-events: none;
  }

  .login-page::before {
    background: var(--accent-primary);
    top: 20%;
    left: 25%;
  }

  .login-page::after {
    background: hsl(210, 80%, 50%);
    bottom: 20%;
    right: 25%;
  }

  .login-card {
    position: relative;
    z-index: 1;
    background: hsla(222, 28%, 9%, 0.78);
    border: 1px solid hsla(223, 20%, 20%, 0.85);
    backdrop-filter: blur(16px);
    border-radius: 16px;
    padding: 2.5rem;
    width: min(400px, calc(100vw - 2rem));
    box-shadow: 0 8px 32px rgba(0, 0, 0, 0.45);
  }

  .header {
    text-align: center;
    margin-bottom: 2rem;
  }

  .logo {
    font-size: 2.4rem;
    margin-bottom: 0.5rem;
  }

  .title {
    font-family: var(--font-display);
    font-size: 1.6rem;
    font-weight: 700;
    margin-bottom: 0.35rem;
    background: var(--accent-gradient);
    -webkit-background-clip: text;
    background-clip: text;
    -webkit-text-fill-color: transparent;
  }

  .subtitle {
    font-size: 0.85rem;
    color: var(--text-secondary);
  }

  .form-group {
    margin-bottom: 1.2rem;
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
  }

  label {
    font-size: 0.78rem;
    font-weight: 500;
    color: var(--text-secondary);
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }

  input {
    width: 100%;
    padding: 0.8rem 1rem;
    background: hsla(223, 25%, 5%, 0.85);
    border: 1px solid hsla(223, 20%, 20%, 0.85);
    border-radius: 8px;
    color: var(--text-primary);
    font-family: var(--font-sans);
    font-size: 0.92rem;
    outline: none;
    transition: border-color 0.2s ease, box-shadow 0.2s ease;
  }

  input:focus {
    border-color: var(--accent-primary);
    box-shadow: 0 0 8px hsla(180, 75%, 48%, 0.22);
  }

  .btn-login {
    width: 100%;
    padding: 0.9rem;
    margin-top: 1.25rem;
    background: var(--accent-gradient);
    border: none;
    border-radius: 8px;
    color: var(--bg-deep);
    font-family: var(--font-sans);
    font-weight: 600;
    font-size: 0.95rem;
    cursor: pointer;
    box-shadow: var(--accent-glow);
    transition: opacity 0.2s ease, transform 0.15s ease;
  }

  .btn-login:hover:not(:disabled) {
    opacity: 0.94;
  }

  .btn-login:active:not(:disabled) {
    transform: scale(0.985);
  }

  .btn-login:disabled {
    opacity: 0.65;
    cursor: wait;
  }

  .error-message {
    color: hsl(0, 82%, 66%);
    font-size: 0.82rem;
    text-align: center;
    margin-top: 1rem;
    min-height: 1.2rem;
  }

  .shake {
    animation: shake 0.4s ease;
  }

  @keyframes shake {
    0%,
    100% {
      transform: translateX(0);
    }
    20%,
    60% {
      transform: translateX(-6px);
    }
    40%,
    80% {
      transform: translateX(6px);
    }
  }
</style>
