<script>
  // The mark beside a game's status line (heroStatus in lib/gamepage.js), on
  // its page and on the Deck's home page.
  import CircleCheck from 'lucide-svelte/icons/circle-check';
  import CircleDashed from 'lucide-svelte/icons/circle-dashed';
  import CirclePause from 'lucide-svelte/icons/circle-pause';
  import Gamepad2 from 'lucide-svelte/icons/gamepad-2';
  import Monitor from 'lucide-svelte/icons/monitor';
  import RefreshCw from 'lucide-svelte/icons/refresh-cw';
  import TriangleAlert from 'lucide-svelte/icons/triangle-alert';

  export let kind;
  export let size = 15;

  const ICONS = {
    restoring: RefreshCw,
    stopped: CirclePause,
    conflict: TriangleAlert,
    there: TriangleAlert,
    playing: Gamepad2,
    syncing: RefreshCw,
    failed: TriangleAlert,
    refused: TriangleAlert,
    off: CirclePause,
    synced: CircleCheck,
    never: CircleDashed,
    alone: Monitor
  };
</script>

<span class="i {kind}"><svelte:component this={ICONS[kind]} {size} /></span>

<style>
  .i {
    display: grid;
    flex: none;
    color: var(--text-faint);
  }
  .synced,
  .playing {
    color: var(--success);
  }
  .conflict,
  .there,
  .failed,
  .refused {
    color: var(--warn);
  }
  .syncing,
  .restoring {
    color: var(--accent-text);
    animation: turn 1.1s linear infinite;
  }
  @keyframes turn {
    to {
      transform: rotate(360deg);
    }
  }
</style>
