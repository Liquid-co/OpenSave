// Editing a game's "files that shouldn't sync" list.
//
// The verdicts themselves are NEVER computed here — they come from the daemon,
// which uses the same matcher the sync engine uses. A second, nearly-right
// copy of that matching in the client would be wrong in the worst direction:
// telling someone a file is protected when it is not.
//
// What lives here is only the text editing: turning a tick into a pattern and
// an untick back out again.

/**
 * The pattern that names one file and nothing else.
 *
 * Anchored with a leading slash so it is pinned to the top of the save
 * location. A bare `Config.gs` matches a file of that name at any depth, which
 * is more than was asked for when someone ticks one row.
 */
export const anchoredPattern = (relPath) => '/' + relPath;

export const ruleLines = (text) => (text ?? '').split('\n');

/**
 * Add the rule that excludes one file, if it is not already named.
 * Returns the new text.
 */
export function addExclusion(text, relPath) {
  const anchored = anchoredPattern(relPath);
  const lines = ruleLines(text).filter((l) => l.trim() !== '');
  if (!lines.some((l) => l.trim() === anchored || l.trim() === relPath)) {
    lines.push(anchored);
  }
  return lines.join('\n');
}

/**
 * Drop every line that names this file outright, including a stale `!`
 * exception for it. Returns the new text.
 *
 * This alone may not be enough — a wildcard or folder rule can still be
 * catching the file — which is why the caller asks the daemon afterwards and
 * calls addNegation when it is still excluded. That question cannot be
 * answered here without reimplementing the matcher.
 */
export function removeDirectExclusion(text, relPath) {
  const anchored = anchoredPattern(relPath);
  const lines = ruleLines(text).filter((l) => {
    const t = l.trim();
    return t !== anchored && t !== relPath && t !== '!' + anchored && t !== '!' + relPath;
  });
  return lines.join('\n').replace(/\n{3,}/g, '\n\n');
}

/**
 * Rescue one file from a broader rule.
 *
 * The `!` exception is the only thing that can do this without abandoning the
 * wildcard — deleting `*.log` to keep one log would stop excluding all the
 * others, which is not what was asked.
 */
export function addNegation(text, relPath) {
  const anchored = anchoredPattern(relPath);
  const trimmed = (text ?? '').trimEnd();
  if (ruleLines(trimmed).some((l) => l.trim() === '!' + anchored)) return trimmed;
  return (trimmed + '\n!' + anchored).replace(/^\n+/, '');
}

// "Sync and restore only the files I choose": a `*` as the first rule, so
// every file is excluded — from syncing, and from what a restore changes —
// except the ones a later `!` line takes back in.

/** The line after `*` that keeps a registry-backed save syncing: its capture
 *  is a file at the top of the game's "registry" location. */
export const REGISTRY_LINE = '!/registry.json';

/** Index of the first line that is a rule: not blank, not a # comment. */
function firstRuleIndex(lines) {
  return lines.findIndex((l) => {
    const t = l.trim();
    return t !== '' && !t.startsWith('#');
  });
}

/** Whether the list excludes everything but what it takes back in. */
export function isOnlyChosen(text) {
  const lines = ruleLines((text ?? '').replace(/\r\n/g, '\n'));
  const i = firstRuleIndex(lines);
  return i >= 0 && lines[i].trim() === '*';
}

/**
 * Turn "only the files I choose" on or off. On puts `*` (and REGISTRY_LINE,
 * when the game has a registry location) before the first rule; off takes
 * those lines out again. No other line is touched, and asking for the state
 * the list is already in changes nothing.
 */
export function setOnlyChosen(text, on, hasRegistry = false) {
  const src = text ?? '';
  if (isOnlyChosen(src) === on) return src;
  const crlf = src.includes('\r\n');
  const lines = ruleLines(src.replace(/\r\n/g, '\n'));
  const i = firstRuleIndex(lines);
  let out;
  if (on) {
    const add = hasRegistry ? ['*', REGISTRY_LINE] : ['*'];
    if (i < 0) {
      const head = lines.join('\n').trimEnd();
      out = head ? head + '\n' + add.join('\n') : add.join('\n');
    } else {
      lines.splice(i, 0, ...add);
      out = lines.join('\n');
    }
  } else {
    const n = lines[i + 1]?.trim() === REGISTRY_LINE ? 2 : 1;
    lines.splice(i, n);
    out = lines.join('\n');
  }
  return crlf ? out.replace(/\n/g, '\r\n') : out;
}

/** Whether the list has any rule at all, so turning the switch on changes
 *  what an existing list means. */
export const hasRules = (text) => firstRuleIndex(ruleLines((text ?? '').replace(/\r\n/g, '\n'))) >= 0;

/** How many rules the list holds, for saying so in a few words. */
export const countRules = (text) =>
  ruleLines((text ?? '').replace(/\r\n/g, '\n')).filter((l) => l.trim() !== '' && !l.trim().startsWith('#')).length;

/**
 * The rules a restore applies, as the daemon builds them
 * (daemon.RestoreIgnoreText): the sync list, then the restore list, read
 * after it — so a line there adds a file a restore leaves alone and a "!"
 * line takes one away. Sent as one text to have the daemon judge files.
 */
export const restoreRules = (syncText, restoreText) => (syncText ?? '') + '\n' + (restoreText ?? '');
