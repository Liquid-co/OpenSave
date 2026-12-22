<script>
  // The picture beside something that needs you, or that happened: the game's
  // cover, two newly found games' covers cut on a slant, or the device that is
  // asking. Sized by --w and --h where it is used.
  import Monitor from 'lucide-svelte/icons/monitor';
  import Gamepad2 from 'lucide-svelte/icons/gamepad-2';
  import { games, newGames } from '../lib/stores.js';
  import { gameCover, coverURL } from '../lib/api.js';
  import { isHandheld } from '../lib/devices.js';
  import CoverImage from './CoverImage.svelte';
  import DefaultCover from './ui/DefaultCover.svelte';

  /** One of the things that need you (lib/needsyou.js), or of the news. */
  export let item;
  /** Shown where there is no game to show. */
  export let icon = null;

  $: game = item.gameId ? $games[item.gameId] : null;
  $: pictures = game
    ? [{ name: game.name, src: gameCover(game, true) }]
    : item.offer
      ? [{ name: item.offer.gameName, src: coverURL('', true, item.offer.gameName) }]
      : item.kind === 'new'
        ? $newGames.slice(0, 2).map((g) => ({ name: g.name, src: coverURL(g.appId, true, g.name) }))
        : [];
</script>

<span class="cover" class:two={pictures.length > 1} aria-hidden="true">
  {#each pictures as p, i (i)}
    <span class="art"><DefaultCover name={p.name} /><CoverImage src={p.src} alt="" /></span>
  {:else}
    <svelte:component this={icon ?? (isHandheld(item.device) ? Gamepad2 : Monitor)} size={18} />
  {/each}
</span>

<style>
  .cover {
    position: relative;
    flex: none;
    width: var(--w, 36px);
    height: var(--h, 48px);
    display: grid;
    place-items: center;
    overflow: hidden;
    border-radius: calc(4px * var(--round, 1));
    background: var(--bg-active);
    color: var(--text-dim);
  }
  /* A hairline inside the edge, so a dark cover still has one. */
  .cover::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: inherit;
    box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.08);
  }
  .art {
    position: absolute;
    inset: 0;
  }
  .two .art:first-child {
    clip-path: polygon(0 0, 100% 0, 100% 36%, 0 64%);
  }
  .two .art:last-child {
    clip-path: polygon(100% 36%, 100% 100%, 0 100%, 0 64%);
  }
  .art :global(img) {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
</style>
