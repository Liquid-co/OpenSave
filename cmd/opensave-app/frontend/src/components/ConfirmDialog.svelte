<script>
  import { holdsDialog } from '../lib/dialogs.js';
  import { dialogOut } from '../lib/motion.js';
  import { confirmRequest, answerConfirm } from '../lib/stores.js';
  import { backdropClose } from '../lib/backdrop.js';
  import { answerFor } from '../lib/answerkeys.js';
  import { giveFocusBack } from '../lib/focusback.js';

  let confirmBtn;
  let panel;

  // Focus the primary action as soon as the dialog appears so Enter/Escape
  // work immediately, like a native dialog would.
  $: if ($confirmRequest && confirmBtn) confirmBtn.focus();

  // Answered, the question gives the focus back to what asked it.
  function givesFocusBack(node) {
    const opener = document.activeElement !== document.body ? document.activeElement : null;
    return { destroy: () => giveFocusBack(opener, node) };
  }

  function onKeydown(e) {
    if (!$confirmRequest) return;
    const answer = answerFor(e.key, panel, document.activeElement);
    if (answer === null) return;
    e.preventDefault();
    answerConfirm(answer);
  }
</script>

<svelte:window on:keydown={onKeydown} />

{#if $confirmRequest}
  <div class="backdrop" use:backdropClose={() => answerConfirm(false)} role="presentation" out:dialogOut|global>
    <div class="modal card" bind:this={panel} role="alertdialog" aria-modal="true" use:holdsDialog use:givesFocusBack aria-label={$confirmRequest.title}>
      <h3>{$confirmRequest.title}</h3>
      <p class="message">{$confirmRequest.message}</p>
      <div class="actions">
        <button class="btn" on:click={() => answerConfirm(false)}>{$confirmRequest.cancelText}</button>
        <button
          class="btn primary"
          class:danger={$confirmRequest.danger}
          bind:this={confirmBtn}
          on:click={() => answerConfirm(true)}
        >
          {$confirmRequest.confirmText}
        </button>
      </div>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: var(--overlay);
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 96; /* above the conflict modal (90) — confirms are always the top question */
    padding: 32px;
  }
  .modal {
    width: min(440px, 100%);
    background: var(--bg-raised);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-lg);
    padding: 22px 24px 20px;
    box-shadow: var(--shadow);
  }
  h3 {
    margin: 0 0 10px;
    font-size: var(--text-base);
  }
  .message {
    color: var(--text-dim);
    font-size: var(--text-md);
    line-height: 1.5;
    margin: 0 0 18px;
    word-break: break-word;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 10px;
  }
  /* The one action the dialog exists for, so solid rather than tinted. */
  .btn.danger {
    background: var(--danger);
    border-color: transparent;
    color: #fff;
  }
  .btn.danger:hover {
    background: var(--danger);
    filter: brightness(1.1);
  }
</style>
