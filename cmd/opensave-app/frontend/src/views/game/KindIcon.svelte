<script>
  // Why a snapshot was taken, as a picture: the save changing, you, the end of
  // a session, a safety copy, one that came from another device. The row's own
  // words say the same, so a screen reader is not told twice.
  import Save from 'lucide-svelte/icons/save';
  import Camera from 'lucide-svelte/icons/camera';
  import Gamepad2 from 'lucide-svelte/icons/gamepad-2';
  import Shield from 'lucide-svelte/icons/shield';
  import Flag from 'lucide-svelte/icons/flag';
  import GitBranch from 'lucide-svelte/icons/git-branch';
  import ArrowDownToLine from 'lucide-svelte/icons/arrow-down-to-line';
  import { kindIcon } from '../../lib/snapshots.js';

  /** What snapshotKind says of it. */
  export let kind;
  /** The colour of the device it came from, when it came from one. */
  export let colour = '';

  const icons = { save: Save, camera: Camera, gamepad: Gamepad2, shield: Shield, flag: Flag, branch: GitBranch, arrived: ArrowDownToLine };
</script>

<span class="kind-icon {kind.kind}" style={colour ? `color: ${colour}` : ''} aria-hidden="true"><svelte:component this={icons[kindIcon(kind)]} size={15} /></span>

<style>
  .kind-icon {
    flex: none;
    width: 28px;
    height: 28px;
    margin-right: -2px;
    border-radius: calc(8px * var(--round, 1));
    display: grid;
    place-items: center;
    background: var(--btn-bg);
    color: var(--text-dim);
  }
  /* The same colours as the row's edge. */
  .safety {
    color: var(--warn);
  }
  .manual {
    color: var(--accent-text);
  }
  .session {
    color: var(--success);
  }
</style>
