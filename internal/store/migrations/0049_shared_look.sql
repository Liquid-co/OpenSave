-- How the app looks (theme, accent colours, themes of your own) when it is
-- shared with the other devices: "Same look on my other devices". One row.
-- The look itself is the app's own JSON, kept as given; changed_ms is when it
-- was last changed, on whichever device changed it, so the newest wins.
-- shared is whether this device takes part: one that does not neither sends
-- its look nor takes another's.
CREATE TABLE shared_look (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    look       TEXT    NOT NULL DEFAULT '',
    changed_ms INTEGER NOT NULL DEFAULT 0,
    shared     INTEGER NOT NULL DEFAULT 0
);
