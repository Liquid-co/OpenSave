<script>
  // About: a picture that moves, another one each time (lib/aboutpage.js), and
  // under it how to keep OpenSave going — with money or without. The code to
  // scan is always in sight, not behind a button.
  import { onMount } from 'svelte';
  import { get } from 'svelte/store';
  import { fade } from 'svelte/transition';
  import Heart from 'lucide-svelte/icons/heart';
  import Bug from 'lucide-svelte/icons/bug';
  import Lightbulb from 'lucide-svelte/icons/lightbulb';
  import Languages from 'lucide-svelte/icons/languages';
  import Star from 'lucide-svelte/icons/star';
  import ArrowUpRight from 'lucide-svelte/icons/arrow-up-right';
  import ArrowRight from 'lucide-svelte/icons/arrow-right';
  import qrcode from 'qrcode-generator';
  import { api, native } from '../../../lib/api.js';
  import { games, navigate } from '../../../lib/stores.js';
  import { closeSettings } from '../../../lib/settingsmenu.js';
  import { DISCORD_URL, DONATE_URL, GITHUB_URL, BUG_URL, IDEA_URL, TRANSLATE_URL } from '../../../lib/links.js';
  import { ENOUGH_COVERS, pickPicture, lastPicture, rememberPicture, pictureGames, playedInAll, hoursToSay, inHours, loadCovers, dropCovers } from '../../../lib/aboutpage.js';
  import { gated, motionOn } from '../../../lib/motion.js';
  import { t } from '../../../lib/i18n.js';
  import CoverFlow from '../about/CoverFlow.svelte';
  import CoverWall from '../about/CoverWall.svelte';
  import BrickGame from '../about/BrickGame.svelte';

  const PICTURE = { flow: CoverFlow, wall: CoverWall, bricks: BrickGame };
  let picture = '';
  let covers = [];
  let known = false; // which headline it is
  let hours = 0;

  let left = false;
  onMount(() => {
    open();
    return () => {
      left = true;
      dropCovers(covers);
    };
  });
  async function open() {
    // The hours on every device are Activity's; without its answer soon, those
    // of this one.
    const report = await Promise.race([
      api.get('/api/activity?limit=1').then((r) => r?.games ?? [], () => []),
      new Promise((r) => setTimeout(() => r([]), 1200))
    ]);
    if (left) return;
    const all = get(games);
    const list = pictureGames(all, report);
    let pick = pickPicture(list.length, lastPicture());
    if (pick !== 'bricks') hours = hoursToSay(playedInAll(all, report));
    known = true;
    if (pick !== 'bricks') {
      const got = await loadCovers(list);
      if (left) return dropCovers(got);
      if (got.length < ENOUGH_COVERS) {
        dropCovers(got);
        pick = 'bricks';
      } else covers = got;
    }
    rememberPicture(pick);
    picture = pick;
  }

  // Nothing moves while nobody can see it.
  let hidden = false;
  const seen = () => (hidden = document.hidden);

  // The donation page as a QR code, made here — no request leaves the app —
  // so paying from a phone needs no typing. Level M forgives a little screen
  // glare; the plate round it is the white margin a reader needs.
  const qrSvg = (() => {
    const qr = qrcode(0, 'M');
    qr.addData(DONATE_URL);
    qr.make();
    return qr.createSvgTag({ cellSize: 4, margin: 0, scalable: true });
  })();
  let donating = false;
  function donate() {
    native.openExternal(DONATE_URL);
    donating = true;
  }

  $: ways = [
    { icon: Bug, label: $t('settings.about.reportBug'), url: BUG_URL },
    { icon: Lightbulb, label: $t('settings.about.shareIdea'), url: IDEA_URL },
    { icon: Languages, label: $t('settings.about.translate'), url: TRANSLATE_URL },
    { icon: Star, label: $t('settings.about.star'), url: GITHUB_URL }
  ];
  function whatsNew() {
    closeSettings();
    navigate('changelog');
  }
  const appear = gated(fade);
</script>

<svelte:document on:visibilitychange={seen} />

<div class="about">
  <div class="picture">
    {#if picture}
      <div in:appear={{ duration: 260 }}><svelte:component this={PICTURE[picture]} {...picture === 'bricks' ? {} : { covers }} moving={$motionOn && !hidden} /></div>
    {/if}
  </div>
  <div class="ask" id="set-support">
    <h4 class:unknown={!known}>{hours ? $t('settings.about.headHours', inHours(hours)) : $t('settings.about.head')}</h4>
    <p class="why">{$t('settings.about.why')}</p>
    <div class="give">
      <button class="btn primary" on:click={donate}><Heart size={16} />{$t('settings.about.donate')}</button>
      <span aria-live="polite">{donating ? $t('settings.about.thanks') : $t('settings.about.paidOn')}</span>
    </div>
    <div class="scan">
      <!-- Dark on a light plate in every theme: phone cameras read an inverted
           code badly. -->
      <div class="plate" aria-hidden="true">{@html qrSvg}</div>
      <span>{$t('settings.about.scan')}</span>
    </div>
    <div class="other">
      <h5>{$t('settings.about.otherWays')}</h5>
      <div class="ways">
        {#each ways as w}
          <button on:click={() => native.openExternal(w.url)}><svelte:component this={w.icon} size={16} /><span>{w.label}</span><ArrowUpRight size={13} /></button>
        {/each}
      </div>
    </div>
    <div class="last">
      <span>{$t('settings.about.licence')}</span>
      <button id="set-version" on:click={whatsNew}>{$t('sidebar.nav.whatsNew')}<ArrowRight size={13} /></button>
      <button id="set-discord" on:click={() => native.openExternal(DISCORD_URL)}>Discord<ArrowUpRight size={13} /></button>
      <button on:click={() => native.openExternal(GITHUB_URL)}>GitHub<ArrowUpRight size={13} /></button>
    </div>
  </div>
</div>

<style>
  /* Four sizes, by the room there is (SettingsMenu's pane): the picture and
     the QR code shrink together, so that everything is on the page at once. */
  .about {
    --high: 330px; /* the picture */
    --u: 1; /* how large it is drawn, made for 330 high */
    --lift: 0px; /* and how much of its top is left away */
    --side: 26px;
    --qr: 222px;
    --picture-end: var(--bg);
    flex: 1;
    display: flex;
    flex-direction: column;
  }
  /* The picture is dark in every theme, the title over it with it. */
  :global(:root[data-theme='light']) .about {
    --picture-end: #0c0c0d;
  }
  :global(:root[data-deck='on']) .about {
    --side: 32px;
  }
  .picture {
    position: relative;
    flex: none;
    height: var(--high);
    overflow: hidden;
    background: #0c0c0d;
    color: #ececef;
  }
  .ask {
    position: relative;
    flex: 1;
    display: flex;
    flex-direction: column;
    padding: 22px var(--side) 14px;
    transition: background 0.6s;
  }
  .ask:global(.found) {
    background: rgba(var(--accent-rgb), 0.1);
    transition: none;
  }
  h4,
  .why,
  .give {
    margin-right: calc(var(--qr) + 24px);
  }
  h4 {
    font-size: var(--text-xl);
    font-weight: 700;
    line-height: 1.25;
  }
  .unknown {
    visibility: hidden;
  }
  .why {
    max-width: 62ch;
    margin-top: 7px;
    color: var(--text-dim);
    font-size: var(--text-md);
    line-height: 1.55;
  }
  .give {
    display: flex;
    align-items: center;
    gap: 8px 14px;
    flex-wrap: wrap;
    margin-top: 17px;
    font-size: var(--text-sm);
    color: var(--text-faint);
  }
  .give .btn {
    padding: 0 20px;
    min-height: 38px;
    font-size: var(--text-base);
  }
  /* Half over the picture, beside the button. */
  .scan {
    position: absolute;
    right: var(--side);
    top: calc(var(--qr) * -0.4);
    width: var(--qr);
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 9px;
    font-size: var(--text-md);
    font-weight: 600;
  }
  .plate {
    width: var(--qr);
    height: var(--qr);
    /* Four of the code's own squares, the margin a reader looks for. */
    padding: calc(var(--qr) * 0.108);
    border-radius: calc(14px * var(--round, 1));
    background: #fff;
    box-shadow: 0 10px 30px rgba(0, 0, 0, 0.4);
  }
  .plate :global(svg) {
    display: block;
    width: 100%;
    height: 100%;
    shape-rendering: crispEdges;
  }
  .other {
    margin-top: auto;
    padding-top: 20px;
  }
  h5 {
    margin-bottom: 10px;
    font-size: var(--text-md);
    font-weight: 600;
  }
  .ways {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 10px;
  }
  .ways button {
    display: flex;
    align-items: center;
    gap: 9px;
    min-width: 0;
    min-height: 44px;
    padding: 0 12px;
    border: 1px solid var(--border-strong);
    border-radius: calc(9px * var(--round, 1));
    background: var(--bg-raised);
    color: var(--text);
    font: inherit;
    font-size: var(--text-md);
    font-weight: 600;
    cursor: pointer;
    transition:
      background 0.15s,
      border-color 0.15s;
  }
  .ways button:hover {
    background: var(--bg-hover);
  }
  .ways button:active {
    background: var(--bg-active);
  }
  .ways span {
    flex: 1;
    min-width: 0;
    text-align: left;
    line-height: 1.2;
  }
  .ways :global(svg) {
    flex: none;
    color: var(--text-dim);
  }
  .last {
    display: flex;
    align-items: center;
    gap: 6px 18px;
    margin-top: 14px;
    padding-top: 10px;
    border-top: 1px solid var(--border);
    font-size: var(--text-sm);
    color: var(--text-dim);
  }
  .last span {
    flex: 1;
  }
  .last button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 4px 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    cursor: pointer;
    transition: color 0.15s;
  }
  .last button:hover {
    color: var(--text);
  }
  .last button:global(.found) {
    color: var(--accent-text);
    transition: none;
  }

  @container about (max-width: 820px) {
    .ways :global(svg:last-child) {
      display: none;
    }
  }
  @container about (max-height: 659px) {
    .about {
      --high: 285px;
      --u: 0.8636;
      --qr: 200px;
    }
    .ask {
      padding-top: 18px;
      padding-bottom: 10px;
    }
    .other {
      padding-top: 14px;
    }
  }
  @container about (max-height: 614px) or (max-width: 760px) {
    .about {
      --high: 240px;
      --u: 0.7273;
      --side: 20px;
      --qr: 178px;
    }
    .ask {
      padding-top: 16px;
    }
    .give {
      margin-top: 13px;
      column-gap: 12px;
      font-size: var(--text-xs);
    }
    .ways {
      gap: 8px;
    }
    .ways button {
      min-height: 38px;
      padding: 0 10px;
      gap: 8px;
      font-size: var(--text-sm);
    }
    .last {
      margin-top: 10px;
      padding-top: 7px;
    }
  }
  @container about (max-height: 519px) or (max-width: 560px) {
    .about {
      --high: 124px;
      --u: 0.42;
      --lift: 16px;
      --qr: 140px;
    }
    h4 {
      font-size: var(--text-lg);
    }
    .why,
    .scan {
      font-size: var(--text-sm);
    }
  }
  @container about (max-width: 560px) {
    .ways {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
