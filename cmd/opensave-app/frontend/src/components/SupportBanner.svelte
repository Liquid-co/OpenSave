<script>
  // Asking for support on the What's new page, where people see what an
  // update brought them: one slim line under the Discord banner, there for
  // who looks for it and in nobody's way.
  import Heart from 'lucide-svelte/icons/heart';
  import { native } from '../lib/api.js';
  import { DONATE_URL } from '../lib/links.js';
  import { t } from '../lib/i18n.js';
</script>

<button class="support-banner" on:click={() => native.openExternal(DONATE_URL)}>
  <span class="mark" aria-hidden="true"><Heart size={15} /></span>
  <span class="text"><span class="title">{$t('supportBanner.title')}</span> <span class="sub">{$t('supportBanner.sub')}</span></span>
  <span class="cta">{$t('supportBanner.donate')}</span>
</button>

<style>
  .support-banner {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    margin-top: 8px;
    padding: 9px 18px;
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    font-size: var(--text-sm);
    line-height: 1.45;
    text-align: left;
    cursor: pointer;
    transition: background-color 0.15s ease;
  }
  .support-banner:hover {
    background: var(--bg-hover);
  }
  .mark {
    flex: none;
    display: grid;
    color: rgb(var(--heart-rgb));
  }
  .mark :global(svg) {
    fill: currentColor;
  }
  .text {
    flex: 1;
    min-width: 0;
  }
  .title {
    margin-right: 6px;
    font-weight: 600;
    color: var(--text);
  }
  .cta {
    flex: none;
    font-weight: 600;
    color: var(--accent-label);
  }
  .support-banner:hover .cta {
    text-decoration: underline;
  }
</style>
