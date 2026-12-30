import { describe, it, expect } from 'vitest';
import {
  addExclusion,
  addNegation,
  anchoredPattern,
  removeDirectExclusion,
  isOnlyChosen,
  setOnlyChosen,
  hasRules,
  countRules,
  REGISTRY_LINE,
  restoreRules
} from './ignorerules.js';

describe('addExclusion', () => {
  // Anchored, because ticking one row means that one file. A bare
  // "Config.gs" would also catch a Config.gs three folders down, which is
  // more than was asked for.
  it('anchors the pattern to the file that was ticked', () => {
    expect(addExclusion('', 'Config.gs')).toBe('/Config.gs');
    expect(addExclusion('', 'logs/debug.log')).toBe('/logs/debug.log');
  });

  it('keeps existing rules and appends', () => {
    expect(addExclusion('*.log', 'Config.gs')).toBe('*.log\n/Config.gs');
  });

  it('does not add the same rule twice', () => {
    expect(addExclusion('/Config.gs', 'Config.gs')).toBe('/Config.gs');
    // Also recognises the unanchored form someone may have typed themselves.
    expect(addExclusion('Config.gs', 'Config.gs')).toBe('Config.gs');
  });

  it('drops blank lines rather than accumulating them', () => {
    expect(addExclusion('*.log\n\n\n', 'Config.gs')).toBe('*.log\n/Config.gs');
  });
});

describe('removeDirectExclusion', () => {
  it('removes the rule naming the file, anchored or not', () => {
    expect(removeDirectExclusion('/Config.gs', 'Config.gs')).toBe('');
    expect(removeDirectExclusion('Config.gs', 'Config.gs')).toBe('');
  });

  it('leaves every other rule alone', () => {
    expect(removeDirectExclusion('*.log\n/Config.gs\nlogs/', 'Config.gs')).toBe('*.log\nlogs/');
  });

  // A wildcard is not something to delete on the user's behalf: dropping
  // "*.log" to keep one log would stop excluding all the others.
  it('does not touch a wildcard that happens to catch the file', () => {
    expect(removeDirectExclusion('*.log', 'logs/debug.log')).toBe('*.log');
  });

  it('clears a stale negation for the same file', () => {
    expect(removeDirectExclusion('*.log\n!/logs/keep.log', 'logs/keep.log')).toBe('*.log');
  });
});

describe('addNegation', () => {
  // The only way to rescue one file from a broader rule without abandoning
  // the rule.
  it('adds an exception under the rule that is catching it', () => {
    expect(addNegation('*.log', 'logs/keep.log')).toBe('*.log\n!/logs/keep.log');
  });

  it('is idempotent', () => {
    const once = addNegation('*.log', 'logs/keep.log');
    expect(addNegation(once, 'logs/keep.log')).toBe(once);
  });

  it('does not leave a leading blank line when the list was empty', () => {
    expect(addNegation('', 'Config.gs')).toBe('!/Config.gs');
  });
});

describe('the untick round trip', () => {
  // What the app actually does: drop any direct rule, ask the daemon whether
  // the file still cannot sync, and only then add an exception. Reproduced
  // here with the daemon's answer stubbed, since the verdict itself is never
  // computed in the client.
  const untick = (text, relPath, stillExcludedAfter) => {
    const cleaned = removeDirectExclusion(text, relPath);
    return stillExcludedAfter(cleaned) ? addNegation(cleaned, relPath) : cleaned;
  };

  it('just removes the line when that was the only thing excluding it', () => {
    expect(untick('/Config.gs', 'Config.gs', () => false)).toBe('');
  });

  it('adds an exception when a wildcard is still catching it', () => {
    expect(untick('*.log', 'logs/keep.log', () => true)).toBe('*.log\n!/logs/keep.log');
  });

  it('leaves the rest of the list working', () => {
    const out = untick('*.log\nlogs/\n/Config.gs', 'Config.gs', () => false);
    expect(out).toBe('*.log\nlogs/');
  });
});

describe('anchoredPattern', () => {
  it('is what the other helpers agree on', () => {
    expect(anchoredPattern('a/b.txt')).toBe('/a/b.txt');
  });
});

describe('isOnlyChosen', () => {
  // The switch reads the list rather than a setting of its own, so the text
  // and the switch can never disagree.
  it('is on when the first rule is a lone *', () => {
    expect(isOnlyChosen('*\n!*.sav')).toBe(true);
    expect(isOnlyChosen('# mine\n\n  *  \n!*.sav')).toBe(true);
    expect(isOnlyChosen('*\r\n!*.sav')).toBe(true);
  });
  it('is off otherwise', () => {
    expect(isOnlyChosen('')).toBe(false);
    expect(isOnlyChosen('# only a comment')).toBe(false);
    expect(isOnlyChosen('config.ini\n*')).toBe(false);
    expect(isOnlyChosen('*.log')).toBe(false);
  });
});

describe('setOnlyChosen', () => {
  it('puts * before the first rule and touches nothing else', () => {
    const text = '# my rules\nconfig.ini\n!keep.ini';
    expect(setOnlyChosen(text, true)).toBe('# my rules\n*\nconfig.ini\n!keep.ini');
  });
  it('adds the registry line after * when the game has a registry location', () => {
    expect(setOnlyChosen('', true, true)).toBe('*\n' + REGISTRY_LINE);
  });
  it('turned off, takes out exactly what it put in', () => {
    for (const text of ['', '# c\nconfig.ini\n!*.sav', 'a\r\nb']) {
      for (const reg of [false, true]) {
        expect(setOnlyChosen(setOnlyChosen(text, true, reg), false)).toBe(text);
      }
    }
  });
  it('leaves a list already in that state as it is', () => {
    expect(setOnlyChosen('*\n!*.sav', true, true)).toBe('*\n!*.sav');
    expect(setOnlyChosen('config.ini', false)).toBe('config.ini');
  });
  it('appends after comments when there is no rule yet', () => {
    expect(setOnlyChosen('# notes', true)).toBe('# notes\n*');
  });
});

describe('hasRules', () => {
  it('ignores blank lines and comments', () => {
    expect(hasRules('\n# c\n  ')).toBe(false);
    expect(hasRules('# c\nx')).toBe(true);
  });
});

describe('countRules', () => {
  it('counts the lines that are rules, not blanks and comments', () => {
    expect(countRules('')).toBe(0);
    expect(countRules(undefined)).toBe(0);
    expect(countRules('\n# graphics\n  \n')).toBe(0);
    expect(countRules('# graphics\r\nConfig.gs\r\n\r\n*.log\r\n')).toBe(2);
    expect(countRules('*.log\n!keep.log')).toBe(2);
  });
});

describe('restoreRules', () => {
  // The restore list is read after the sync list, so the two go to the daemon
  // as one text, in that order: a "!" line in the restore list can then undo
  // a sync exclusion for restores.
  it('puts the restore list after the sync list', () => {
    expect(restoreRules('local.cfg', '!local.cfg')).toBe('local.cfg\n!local.cfg');
  });
  it('copes with either list empty or missing', () => {
    expect(restoreRules('', 'config.ini')).toBe('\nconfig.ini');
    expect(restoreRules(undefined, undefined)).toBe('\n');
  });
});
