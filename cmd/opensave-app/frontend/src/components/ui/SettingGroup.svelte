<script>
  // Settings that belong together, in one rounded panel, rows ruled apart
  // (SettingRow), under a title that says what they are about. `hint` is for
  // what holds for all of them, said once instead of on every row; `action`
  // for a button that acts on the whole group, at the end of its title.
  export let title = '';
  export let hint = '';
</script>

<section class="sgroup">
  {#if title}
    <div class="top">
      <div>
        <h3>{title}</h3>
        {#if hint}<p>{hint}</p>{/if}
      </div>
      <slot name="action" />
    </div>
  {/if}
  <div class="rows"><slot /></div>
</section>

<style>
  .sgroup {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 0 4px;
  }
  h3 {
    font-size: var(--text-md);
    font-weight: 600;
    color: var(--text-dim);
  }
  p {
    margin-top: 1px;
    font-size: var(--text-md);
    line-height: 1.4;
    color: var(--text-dim);
  }
  .rows {
    border-radius: calc(12px * var(--round, 1));
    background: var(--bg-raised);
    border: 1px solid var(--border);
  }
  /* Rows that fold in and out are in a box of their own, which takes the
     rule its first row leaves off. */
  .rows > :global(* + :not(.srow)) {
    border-top: 1px solid var(--border);
  }
</style>
