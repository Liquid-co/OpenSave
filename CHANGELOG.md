# Changelog

All notable changes to OpenSave are documented here. This project adheres to
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Fixed

- **Backing up to Nextcloud and ownCloud over WebDAV works again.** Since 2.5.0
  nothing arrived there. An upload goes up under a name of its own until all of
  it is there, and that name ended in `.part`, which both keep for themselves
  and refuse. What did not get through is sent by itself after you update.

## [2.5.1] — 2026-12-30

OpenSave opens with a new interface; the one you know is a press away in
Settings. Syncing is safer in many small ways: a save is whole again after a
crash, a restored file stays, and a full disk no longer costs a save or a
backup. Signing in to Google Drive and Dropbox works on Linux and the Steam
Deck without pasting anything.

Three of the fixes are security issues, so please update, and update every
device.

If you need to go back, 2.5.0 still reads what 2.5.1 writes.

### Security

- **A device's word that it has synced is checked.** Over the internet, anyone in
  your sync room could send that message in another device's name. OpenSave
  believed it, and a save could be deleted, or one you had restored could be
  replaced. These messages are now signed by the device that sends them, and
  refused if they are not. Update every device: one on 2.5.0 or older is not
  protected until you do.
- **A web page can no longer read from OpenSave.** While OpenSave was running, a
  web page open in a browser on the same computer could make its own address
  point at that computer, and read OpenSave's settings that way: the password
  of a WebDAV cloud backup, the code of your internet sync room, and the names,
  folders and file lists of your games. It could also start a sync, but not read
  what is in a save, or change a save or a setting itself. Requests that come
  in under a website's name are now refused. After updating, consider changing
  your WebDAV password and your room code.
- **A cloud sign-in is finished only by its own answer.** While OpenSave waited
  for you to sign in to Google Drive, Dropbox or OneDrive, a web page could
  send your browser to the address it was waiting on, with a code of the page's
  own. That could end your sign-in, and if the provider had taken the code,
  OpenSave would have been signed in to someone else's account and sent your
  backups there. Such an answer is now ignored, and your sign-in stays open. If
  you finish one by pasting, paste the whole address your browser lands on.

### Changed

- **"Sync automatically" is one switch for all your devices.** It was each
  device's own: turned off on one, the game went on syncing with that very
  device, because the others still had it on. Turning it off or on for a game
  now does so on every paired device that has the game, and one that is away
  follows when they are next in touch. The other device shows a note, and
  Activity keeps who turned it. "Sync now" still works while it is off. Where
  two devices have it differently when you update, off counts. A device on
  2.5.0 or older keeps its own switch.
- **"Files that shouldn't sync" is one list for all your devices.** It was each
  device's own, so a file left out on one was still taken from there by the
  others, which could then ask which save to keep over it. Changing the list on
  one device now changes it on every paired device that has the game, and one
  that is away follows when they are next in touch. Each device keeps its own
  version of the files on it. When you update, a device without a list takes
  the other's; two that differ both stay until you change either. The restore
  list stays each device's own, and so does the list of a device on 2.5.0 or
  older.
- **Starting a different OpenSave replaces the one running.** On Windows,
  starting a new build or a portable copy while another OpenSave ran, often
  unseen in the tray, only brought back the old window. The one running is now
  asked to quit, and the one you started takes its place. Starting the same
  program twice still shows the window that is there. (#193)
- **Restoring a snapshot leaves the files you excluded from syncing as they
  are.** Restoring a snapshot, putting back an emptied save and switching
  branches used to write every file in the snapshot, overwriting a device's
  own settings and logs with old copies and deleting ones the snapshot did
  not have. They now leave excluded files alone, as a cloud or backup-file
  restore already did — including the settings files the game database names
  for recognised games. Snapshots still capture these files: restore one on
  its own from its snapshot to bring it back. Switching to a branch started
  empty now also leaves them in place. Restores are also gentler on the files they
  leave: nothing is copied aside and back, so their dates and read-only flags
  stay as they were. The restore preview and `rollback --dry-run` say how many
  files stay as they are; they, a restore from the CLI and putting back an
  emptied save name the ones that are missing and will not be restored, and
  how to bring one back.
- **Sync and restore only the files you choose.** A switch in a game's
  exclusions puts `*` at the top of the list, so everything is excluded except
  the files you take back in — with a line such as `!*.sav`, or by unticking a
  file in the list.

### Added

- **A new interface.** OpenSave opens with a redesigned interface, with the
  same games, saves and settings as before. It has a page for every game with a
  timeline of its last two weeks, new Library, Activity, Devices and Backups
  pages, themes you can make yourself, a layout for the Steam Deck, and an
  About page that shows your own games in motion, or a game of bricks: a
  different one each time you open it. The one you know is still there: "Use
  classic" under Settings → Appearance brings it back, and OpenSave remembers
  which you chose.
- **Closing the window can quit OpenSave.** A switch under Settings → General
  says whether OpenSave stays in the system tray and goes on syncing when its
  window is closed. It is on, as before; turned off, closing the window quits.
  On macOS, which has no tray, closing always quits. (#194)
- **Which snapshot you went back to.** After restoring an older snapshot, a
  game's history in the new interface marks it "In use", and so does `opensave
  snapshots`. The mark goes once the save changes.
- **Why each snapshot was taken, as a picture.** In the new interface every
  snapshot in a game's history shows whether it was your save changing, a
  sync, the end of a session, a safety copy or you.
- **Only the snapshots you marked.** A game's history in the new interface can
  show just the pinned ones, those with a note, the safety copies or the ones
  you took yourself.
- **Going back keeps your place.** In the new interface, going back from a game
  opens the page you came from, scrolled as you left it and with your search
  still there. The mouse's back button and Alt+Left do the same. It can be
  switched off in Settings, under Appearance.
- **A game's tabs stay in reach.** Scrolled down its history in the new
  interface, the tabs stay at the top of the window, with the game's name and
  Play beside them.
- **The save's folder is one press away.** In the new interface "Open folder"
  is a button on a game's page, and the pencil and the star beside its name
  are always there, not only under the pointer.
- **Right-click a snapshot for its menu.** In the new interface it opens where
  you press: files, compare and delete, the same as under its three dots.
- **Which device a game was played on.** Paired devices tell each other when a
  game was played and for how long, so Activity shows play on your other
  devices too. Only the game and the two times are sent. A device on 2.5.0 or
  older does not tell.
- **Supporting OpenSave.** After 100 hours of play in all, the bell has a line
  that leads to where you can donate, and again after 250, 500, 750 and 1,000.
  It comes when nothing needs you, and goes when you put it away. The What's
  new page has a line for it too.
- **Fewer snapshots in the cloud than on this device.** The cloud goes on
  keeping as many automatic snapshots of a game as this device does, or now
  only the newest few, or all of them. Before that deletes anything you are
  told how many copies go and how much space they take. Snapshots you pinned
  stay, and so does the save a device is at. From a terminal it is
  `opensave cloud keep 5`. (#122)
- **A restore list, for when restores should differ from syncing.** Under a
  game's exclusions, "Change what restores leave alone" — or `opensave ignore
  <game> restore` — adds lines read after the exclusions, for restores on this
  device only: a pattern keeps a file that syncs out of every rollback, and a
  line starting with `!` makes restores write back one that does not sync.
- **The window opens as you left it.** The same size, in the same place, and
  filling the screen if it did. If the screen it was on is gone, it opens on
  the one there is. On Linux and macOS it keeps its size, and the desktop
  chooses the place.

### Fixed

- **Signing in to Google Drive or Dropbox no longer ends on an error page.**
  After you approved, the browser was sent back to an address that Linux and the
  Steam Deck do not let an app listen on, and that another program can hold on
  any system, so the only way on was to paste the address by hand. OpenSave now
  uses any free port. An OAuth app of your own, OneDrive included, keeps the
  address you registered it with. (#39)
- **A cloud sign-in finished from the terminal works.** `opensave cloud connect
  --code` started a new sign-in first, and the provider then refused the code.
- **A window filling the screen stays that way.** On Windows, closing it to
  the tray and opening it again, or starting OpenSave a second time, made it
  small.
- **The window fits a small screen the first time too.** On Windows, on a small
  laptop or a handheld, OpenSave opened larger than the screen, with its title
  bar and the button to close it above the top edge.
- **Backing up to the cloud no longer deletes your other devices' copies.**
  After sending a snapshot, a device deletes its older copies of that game past
  the number it keeps. It took every copy it did not know for one of its own,
  so where two devices share a cloud, or a new PC was given the old one's, the
  other's copies went too, ones taken by hand included. A device now deletes
  only copies it sent itself, and never one of a pinned snapshot or of the save
  a device is at. A copy that went up late, after an outage, also no longer
  pushes out newer ones. Update every device that shares a cloud: one on 2.5.0
  or older still cleans up the old way.
- **A WebDAV server that breaks off its list of files is asked again.** Some
  servers, rclone's among them, do so when a file goes while they are listing,
  and the part they sent was taken for everything in the cloud.
- **A changed save folder or a newly added game no longer replaces another
  device's save.** Pointing a game at another folder replaced the other
  device's save with what that folder held, and deleted the files it lacked.
  And for a game added on two devices that already sync something else, each
  with progress of its own, the newer save replaced the older one. A different
  save is now asked about, an empty folder is filled, and a save that only
  moved goes on syncing. If this happened to you, the save that was replaced is
  in that device's history as "before sync replaced local files".
- **Devices that are paired and share a cloud no longer ask about a save they
  know.** A device that had been off was asked about a newer save in the cloud
  that carried on from its own, and taking it led to a conflict nobody had
  caused once both devices were on. Paired devices now tell each other which
  save they are at.
- **Changing the files that shouldn't sync keeps your progress.** Changed while
  another device was off, the save here was taken for the one both had agreed
  on, and that device's older save replaced it without a question. And a file
  taken off the list, with another version on each device, was replaced on one
  of them. The save now stays, and the file is asked about.
- **Choosing the other device's save leaves the files you excluded alone.** It
  wrote over them.
- **A restored file stays.** A file deleted on one device and brought back from
  a snapshot was deleted again on all of them with the next sync.
- **An emptied save comes back as it last was.** Putting it back could bring an
  older snapshot than the save it had been, and with it a file deleted long
  before.
- **After "Put them back", your next changes reach your other devices.** A
  device could go on waiting for files that none of the others had any more,
  and give none of them its save until they came.
- **A restore changes nothing while a save file is open.** With the game
  running, a restore or a switch of branches could write some of the files and
  fail on the rest, and leave a save that was neither. It now says that the
  save is in use, and leaves it as it is.
- **A sync puts a save in place whole.** Broken off half way, it could leave
  files of two different saves beside each other.
- **A save is whole again after a crash.** When OpenSave was closed half way
  through a restore, a switch of branch or a sync, by a crash or a power cut,
  the save was left part old and part new. The next sync asked which save to
  keep, or passed on as deleted the files a restore had not got round to. It
  now puts the save back as it was as soon as it starts again, and Activity
  says so.
- **One answer to a question at a time.** Answered again in a second window or
  in the terminal while the first answer was still being carried out, both
  wrote into the save at once.
- **A save made right after a sync is kept and sent.** One made in the moment
  the sync ended could go unnoticed until the next change.
- **Three or more devices come to the same save.** A question answered on one
  could be asked again by the next, and a device could wait for a save that
  another already had.
- **A new branch keeps its save while a device is still on 2.5.0.** A device
  on 2.5.0 or older that followed to a branch just made could take the folder
  it had emptied for it for a save somebody deleted, and have the files deleted
  on your other devices too, leaving the save only in the history. Nothing is
  deleted on such a request any more. The older device can still ask about its
  own empty folder: put the files back there, and update it.
- **A branch you switch to stays.** With three devices, one that had not
  followed yet could bring the others back, and fill a new empty branch with
  the old save. And a branch just started empty is no longer asked about as a
  save whose files were all deleted.
- **Devices sync as soon as they are paired or back in reach.** It took up to a
  minute.
- **A newer save in the cloud is offered until you answer.** The question could
  go away by itself while a file of the save was open.
- **"Last played" counts a save that changed here** when OpenSave did not see
  the game run, rather than naming the device it was last seen on.
- **A space in a branch's name becomes a hyphen.** It was left out, and "before
  boss" became "beforeboss".
- **"Synced" is said only once both devices hold the same save.** It was said
  as soon as the other device had been asked to take the save: after "keep
  mine", for one, while that device still held its own version.
- **A full disk no longer costs a save or a backup.** A snapshot or a backup
  file that did not fit was cut short and mostly said to be made, and a backup
  file made over an earlier one had emptied that first. Now only a whole one
  is kept, and neither a restore nor taking another device's save goes ahead
  unless the save it replaces could be kept first.
- **A device's own settings files stay on it from the first day.** On a fresh
  install, the files the game database names as a game's settings went on
  syncing until OpenSave was restarted, and an update of the database counted
  only from the next start. Both now count within a minute.
- **Exporting a save never writes into the save itself.** `opensave export` of
  a save in `Documents/Hades` to `Documents` opened each file for writing on
  top of itself and left it empty. It is now refused, and a save folder that
  is a link is exported from where it leads.
- **Snapshots are never kept inside a save.** With the snapshots folder set to
  one inside a save folder, every snapshot became part of the save. Settings
  now refuses such a folder, and one that cannot be written to, and says why.
- **The copy kept of a save from another device holds all of it.** It was made
  as soon as the main folder had arrived, before the game's other save
  locations, so going back to it put older files beside newer ones.
- **An extra save location syncs as soon as it is added.** It waited for the
  next change to the game's files.
- **A game untracked on another device leaves its page.** The page stayed open
  over a game that was no longer there. It now says what happened.
- **An extra save location removed and added again under the same name starts
  afresh.** A late answer about the old folder could be taken for one about
  the new. (#140)
- **Restoring one file of an extra save location puts it in that location.**
  It went into a folder no game reads, and was said to be restored.
- **New games keep as many snapshots as Settings says.** A game that came from
  another device kept 5 whatever was set, and with "keep all" a new game kept
  only the newest 20.
- **Closing a game that does not sync automatically no longer syncs it.**
  Neither does starting or closing one on a Steam Deck with the plugin. The
  snapshot after playing is still taken.
- **Quitting waits for an answer to a conflict that is being carried out,** as
  it does for a sync.
- **Editing a recognised game's exclusions no longer takes a snapshot of an
  unchanged save.** For a game whose settings file the game database names,
  every edit to its list — in the app or with `opensave ignore` — forgot the
  record of the last snapshot, so the next change of any kind took a new one.
- **A save that is one file on one device and a folder on the other no
  longer overwrites either.** A single-file save — an emulator's battery
  save, tracked with "Track a single file instead" — has room for one file,
  and when the other device held that game as a folder with other files in
  it (a game offered from one device and placed at a folder on the other,
  GitHub #185), each of those files was written over the single file, and the
  folder then lost the files the single file no longer listed. Such a pair
  now syncs only while the folder holds nothing but that one file, as when an
  offered single file is placed in an empty folder; otherwise nothing is
  changed on either device, and both say why and what to do about it. The
  same goes for extra save locations.
- **A save file deleted while another program still has it open no longer
  stops a sync.** On Windows such a file — a save the game has just replaced,
  while an antivirus is still scanning it — stays listed for a moment and
  refuses to be read, and OpenSave took it for a file it could not read and
  skipped the whole sync. It is now read again for a moment, and taken as
  deleted once it goes. A file that stays unreadable still stops the sync, as
  before: leaving it out would tell the other device it had been deleted.
- **OpenSave no longer reads the controller while it is in the background.**
  It went on reading the gamepad with another window in front, or hidden in
  the tray, and an Xbox controller on the Xbox Wireless Adapter turned itself
  off a moment after every reconnection (GitHub #191). The controller is now
  read only while OpenSave is the window in use, and not at all with
  controller navigation set to Off. On Windows the app now also reads Xbox
  controllers itself, as games do, instead of leaving it to the web view its
  window is drawn with, which holds on to them until OpenSave quits.
- **Down on a controller reaches a last row that isn't full.** In the Library,
  pressing down above the empty end of the last row did nothing. It now goes to
  the nearest game in that row, and the same holds for any control that isn't
  straight above or below.
- **The outline of a selected button stays with it.** With the keyboard or a
  controller, a button scrolled out of sight left its outline on the title bar
  or the status bar. It now ends where the page does.
- **The Steam Deck's buttons work in OpenSave's window in Game Mode.** The
  Flatpak was not allowed to see controllers, and the part of Linux that draws
  the window leaves out Valve's altogether. OpenSave now reads the Deck's own,
  and those Steam passes on, itself. The Flatpak asks for the use of devices
  for it. In Desktop Mode, where Steam turns the D-pad, A and B into keys,
  they worked before.
- **The Decky plugin says why a save that is one file here and a folder there is
  not synced,** rather than showing the name OpenSave has for it.
- **The Decky plugin names its repository.** Its `package.json` now says where
  the plugin comes from, which plugin stores such as DeckyHub read to know
  whose release it is (GitHub #183); a release checks that it is there.
- **Asking for help on a command only explains it.** Most commands did not know
  `--help` and went ahead: `opensave daemon --help` started a daemon,
  `opensave remove <game> --help` stopped tracking the game, and `opensave
  prune --help` removed the snapshots over your limits. It now prints how that
  one command is used and does nothing else; `opensave help <command>` does
  the same.
- **The CLI's banner shows on a light terminal.** Its "Open" was drawn in a
  fixed near-white and vanished on a light background; it now uses the
  terminal's own text colour.
- **Dates and played times are in the language of the app,** not of the
  computer.
- **A device with brackets in its name keeps them.** "Steam Deck (docked)" was
  "Steam Deck" in the activity list.
- **Three hints in Settings say what is so.** Those on hosting a relay, on the
  folder for saves that arrive and on Untrack all promised something else than
  what happens. And before a game's copies are deleted from the cloud, OpenSave
  says that your other devices' copies of it go too, as they always did.
- **Enter on Cancel cancels.** With the keyboard on the Cancel button of a
  question, such as whether to delete a snapshot, Enter answered yes. The
  keyboard now also goes back to where it was once the question is answered,
  and in Chinese the button is no longer in English.
- **The Transfers panel closes when you press anywhere else.** It stayed over
  the page until Transfers was pressed a second time.
- **Pressing a button on a game's page keeps your place.** With a keyboard or
  a controller, "Sync now" and the others lost it while they ran, and the next
  press started again at the top.

## [2.5.0] — 2026-11-30

Everything from 2.5.0-beta.1 below, now stable, and the fixes since.

On a Steam Deck a game now starts with its newest save, and a game is not
synced while it is being played. Games from your other devices set themselves
up again, and your own devices can be trusted to choose folders. Saves of many
files are much faster, the scan finds more games, and OpenSave is in Chinese,
Simplified and Traditional. Dozens of fixes make syncing safer, and four of
them are security issues, so please update.

Since the beta: a game untracked and tracked again no longer makes another
device delete a file, a game closed just as OpenSave quits no longer races its
shutdown, and notices sit across the page above it.

If you need to go back, 2.4.1 still reads what 2.5.0 writes.

### Fixed

- **A game tracked again no longer makes another device delete a file.**
  After a game was untracked and tracked again, a file that went missing
  from its folder in between could be read as one this device had deleted,
  and the other device deleted its own copy. It was kept in a snapshot, but
  it should never have gone. Snapshots from before the untrack no longer
  count as proof of what the two devices shared, and before deleting
  anything because the other device no longer has it, OpenSave asks that
  device once more. (#177)
- **A game closed just as OpenSave quits no longer races its shutdown.** The
  sync that sends the save on after a session is now stopped and waited for
  at shutdown, like every other sync, and the save goes out at the next
  start instead. (#178)

### Changed

- **Notices sit across the page.** The cards for new games and for a newer
  save in your cloud backup span the page above it, with their buttons side
  by side, so they take half the height. (#175)

## [2.5.0-beta.1] — 2026-11-19

The first beta of 2.5.0. On a Steam Deck a game now starts with its newest
save, and a game is not synced while it is being played. Games from your other
devices set themselves up again, and your own devices can be trusted to choose
folders. Saves of many files are much faster, OpenSave is in Chinese, and
dozens of fixes make syncing safer, four of them security issues. Please try
it, and tell us what breaks.

### Security

- **A sync can no longer reach outside a save folder through a link.** A
  symbolic link or Windows junction inside a tracked save folder was
  followed, so files outside the folder could be read, overwritten or
  deleted by a sync with another device. Links inside a save folder are now
  refused. Reported by Seagulls.
- **A game from another device is never tracked at a folder holding
  programs.** A save that sits beside a game's executable made the scan
  note that folder, and a game arriving from another device, or chosen by a
  device trusted to choose folders, could be tracked there, with that
  device's files written among the game's own. Such a folder is now always
  offered for you to place instead.
- **A paired device's key can no longer be replaced without pairing again.**
  A pairing confirmation this device had not asked for was accepted from
  any device already paired, and it replaced that device's key and address.
  Anyone in the same relay room, or running the relay, could then sync as
  that device: read this device's saves and overwrite them. A device whose
  key really changed now pairs again. Reported by GeneBO98. (#169)
- **An update from another device is installed only if it is a release.**
  An update taken from a paired device was checked only against a checksum
  sent by that same device, so anyone able to answer as it could have their
  own program installed. The download is now checked against the checksums
  published with the release, and refused without one. This works on
  Windows only; elsewhere, update from GitHub. The Windows installer now
  installs exactly the released OpenSave.exe, so installed copies can pass
  this check. Reported by GeneBO98. (#170, #172)

### Fixed

- **"Keep mine" no longer deletes the files you chose to keep.** If the
  other device did not finish taking your version — it went to sleep, or the
  save was very large — the next sync read the files it was missing as
  deletions and removed them here: a save of 300 files could be left with
  100. Only files both devices verifiably hold now count as shared. A sync
  that would delete more than 100 files and more than a tenth of a save is
  held back and asked about, and the conflict window says how many files
  each answer deletes, counted in full. (#22)
- **A touched copy of the last agreed save no longer overwrites the only
  real edit.** When one device still holds the version the two last agreed
  on and the other has changed it, the changed side wins, even if the
  untouched copy's files have a later date. A game's extra save folders
  follow the same rule. (#42, issue #41)
- **An emptied save stays held back while it is still being written.** A
  sync that started while the folder was mid-write could get past the
  "emptied save" question and delete the files on your other devices. It
  now waits for the write to end and decides then. (#62)
- **An edit made while two devices compared their saves is no longer
  lost.** "In sync as of" is stamped with when the comparison began, so a
  change made during it still counts as new. (#63)
- **A file deleted just after a sync no longer comes back when the other
  device's "done" report goes missing.** The report is also what records
  which files both devices hold, so without it a file this device had just
  sent could read as one it never had, and was fetched back. The record is
  now repaired too — except while a save is held back as emptied, where it is
  kept as it is so that "put them back" still works. (#65)
- **Switching branch, or restoring, no longer empties a save and calls it
  done.** A branch whose latest snapshot was missing or damaged was switched
  to anyway: the save folder was cleared, nothing could be put back, and the
  switch reported success. An archive whose checksums were fine but whose
  files could not all be laid out on disk did the same to a restore. The
  snapshot is now checked — there, whole, and able to be laid out — before
  anything is cleared, and if it is not, nothing changes and you are told
  why. If putting it back still fails part-way, the save that was there is
  put back, and a branch switch stays on the branch it was on. (#59, #60)
- **OpenSave's own changes no longer look like the game saving.** Files a
  sync writes or deletes no longer set off a run of automatic snapshots, or a
  sync straight back to the device they came from. A save the game writes
  just after a sync still counts as the game's. (#23)
- **A save folder on another drive letter is found, and you are asked
  first.** When a game's folder is missing at `D:\…` but the same path is on
  `E:\` here, the game's page offers it — "Use this folder" or "Not this
  one" — as does `opensave relocate <game> use|dismiss`. A save on a drive
  this PC does not have at all is shown quietly as not on this device,
  rather than as a warning. (#24)
- **A reply lost on the way through the relay fails after its timeout** and
  is tried again, instead of holding the sync for up to half an hour. (#50)
- **Switching auto-sync off takes effect at once.** A change reported as a
  game's watch was stopping no longer starts a sync. (#58)
- **A new installation starts faster.** Its database is set up in one step
  rather than some 150, which on a busy Windows disk took over 30 seconds;
  and an upgrade that fails part-way leaves the database as it was. (#61)
- **A file deleted in a game's extra save folder no longer comes back.**
  When the other device's "done" report went missing, or the record of what
  both devices hold was rebuilt a moment too late, the deleted file read as
  one this device never had, and the next sync fetched it back. Extra save
  folders now keep track of deletions the way the main save folder does.
  (#49)
- **A deletion is no longer undone after the other device took a save from
  this one.** The same missing record as above, on another path; it is
  repaired the same way, and forgotten when a game is untracked so that a
  game tracked again starts clean. (#70)
- **A deleted save folder counts as missing, not emptied.** Deleting a folder
  removes its files first, so OpenSave sometimes asked whether emptying the
  save was meant, and kept asking after the folder came back. A folder that
  is gone now pauses quietly until it returns. If it comes back empty, or
  with fewer of the files both devices last had, it is held and asked about,
  so it is never synced to your other devices as deletions. (#69)
- **An edit made on both devices right after a sync is no longer lost.**
  Edits within two seconds of the last sync used to count as unchanged, so if
  both devices made one, one quietly replaced the other. Any edit after the
  last sync now counts, and when both devices made one you are asked. (#72)
- **A folder offered on another drive no longer overrides one you set by
  hand.** If you set a game's save folder yourself while OpenSave was
  offering one it found on another drive, the old offer is now dropped
  rather than able to replace your choice. (#68)
- **A local or network folder used for cloud backup that cannot be read is
  reported, not taken for an empty backup.** A NAS that was offline or a
  folder that could not be opened used to look like a backup with nothing in
  it. (#47)
- **"Keep mine" and a branch switch stick until the other device acts.** A
  choice made on one device that the other had not acted on yet — "Keep
  mine" while the other device's user was still deciding, or a branch
  switched by hand while the other device was still on the old one — was
  undone by this device's own next sync. It is now kept, also across a
  restart, until the other device takes it or moves on. (#90, issues #81
  and #85)
- **Two devices no longer ask each other to take a save forever.** When a
  save went back to exactly an earlier state, two devices could each decide
  the other should take theirs, over and over, and the change never
  arrived. They now stop and ask you which to keep. (#78, issue #71)
- **A report that a sync finished is no longer lost on a busy device.** It is
  sent again until it is answered, and recorded once; a lost one used to
  leave a false conflict at the next save. (#80)
- **No snapshots of a save while a sync is still writing it.** A large pull
  could leave dozens of automatic snapshots of a half-copied save, pushing
  the real ones out. An automatic snapshot that could not read every file is
  now discarded and taken again; if a game keeps a file open so that this
  keeps happening, OpenSave says so. (#54)
- **Steam's own bookkeeping file is no longer a save change.** Steam
  rewrites `remotecache.vdf` every time it starts, which took a snapshot of
  a game nobody played and could keep a real change from reaching your
  other devices. It is left out of syncing. (#52)
- **Signing in to cloud backup works again for those it failed for.** The
  browser came back to an error page: the short wait for its return was cut
  off by an earlier attempt or by the page being reloaded. The box to paste
  the address into is also always shown while it waits. (#94, issue #39)
- **A backup to a WebDAV server is checked before it counts.** It is written
  under a temporary name, read back and compared, and only then given its
  real name, so a server that stored it damaged, or a failed retry, can no
  longer leave a broken or replaced backup. (#79, issues #44 and #45)
- **Importing a backup no longer overwrites a snapshot taken moments
  before.** The imported save could be given the same name as a snapshot
  taken just before the import: that snapshot's archive was replaced, and
  the import was not recorded. It now always gets a name of its own. (#99,
  issue #89)
- **Updating no longer cuts off what OpenSave was doing.** The installer
  gave a running OpenSave ten seconds to close before stopping it, which
  could cut off a snapshot being written, a cloud backup on its way up, or
  a restore. It now waits for OpenSave to finish, and OpenSave waits for a
  restore as it does for a snapshot. A backup copy that still did not go
  up — OpenSave stopped, crashed, or was paused until it restarted — is
  sent at the next cloud check rather than never, and an unfinished
  archive left in the backups folder is cleaned up. (#103)
- **A save in a newly made folder is no longer missed.** When a game made a
  folder and its subfolder at once, on a busy PC the subfolder could go
  unwatched, and saves written into it were not noticed until the next
  full check, up to fifteen minutes later. It is now picked up at the next
  change in the folder above it. (#100, issue #91)
- **A save folder that is a link is synced.** Emulator setups such as
  EmuDeck turn an emulator's save folder into a link to another folder. Such
  a folder read as empty: OpenSave held it back as emptied, and "Put them
  back" could then delete the save on your other devices. It is now synced
  as the folder it points at. And while a game is held back, or its files
  are being put back, its held files are never deleted on another device.
  (#110)
- **Turning auto-sync on watches a game's extra save folders too.** Until
  now only its main folder was watched, so a change in another of its
  folders waited for the next sync. (#108, issue #88)
- **A backup folder that is not connected is no longer written to.** With a
  folder on a network share or removable drive as the backup destination, a
  backup taken while it was not connected went onto this PC's own disk and
  counted as done. OpenSave now marks the folder when you choose it, says
  when it is not available, and sends the backup once it is back. (#119,
  issue #46)
- **A device joining with an old copy of a save is not asked which to
  keep.** When one device's save is a state the other already had, from a
  backup or an earlier install, it simply takes the newer save. (#106)
- **A Steam folder holding only Steam's own file is not offered as a game
  with saves.** (#115)
- **A game waiting for a folder no longer stays on Home once it syncs.** And
  when a game is offered, OpenSave now looks for its folder straight away
  rather than at the next hourly scan, so a game you have already played on
  this device starts syncing within seconds.
- **A game's extra save folders get the same protection as its main one.**
  A sync no longer overwrites or deletes files in an additional save
  location without a safety snapshot that holds them first, and resolving a
  conflict there leaves it open if that snapshot, or the other device, is
  not available. "Keep theirs" now takes exactly the other device's copy.
  (#92, #93, issues #82 and #83)
- **Two games can no longer claim the same save folder.** Tracking or moving
  a game is refused when the folder, or one inside or above it, already
  belongs to another game, through a link too; and when OpenSave cannot
  check, it refuses rather than guessing. (#131, issue #130)
- **A save folder OpenSave may not write to is said once.** One under Program
  Files, say, showed the same "access denied" error at every sync. OpenSave
  now says what to do, and tries again in half an hour; a file the game just
  has open is retried as usual. (#114)
- **The "After playing" snapshot is no longer taken twice** when the game
  saved in the very moment its session began. (#125)
- **Importing a backup no longer overwrites another game's save.** A backup
  of a game this device doesn't track could be extracted into a folder that
  belongs to another tracked game, replacing its files before the import was
  refused. The folder is now checked first, and if another game owns it,
  nothing is written. (#141, issue #138)
- **Removing a save location waits for a sync that is writing into it.**
  Removing or moving one of a game's save locations during a sync could
  leave that sync writing into a folder no longer tracked. The change now
  waits up to 30 seconds for the sync to finish, and says so if it is still
  busy. (#139, issue #136)
- **A game offered for a folder is said once.** While it waited on Home, the
  log repeated the same warning at every sync from the other device. (#150)
- **Cemu is found on Windows.** The scan looked in Documents\Cemu, where Cemu
  never keeps its saves; a default install keeps them in %APPDATA%\Cemu.
  (#151, issue #148)
- **The Deck plugin says the version it was released as.** The 2.4.1
  download said 2.4.0, so plugin managers offered the same update again and
  again. (#151, issue #149)
- **A sync that did not reach a device is no longer called "already in
  sync".** `opensave sync` and the Deck plugin now say when another device is
  playing the game, has syncing paused, or the sync with it failed. At a
  launch on the Deck, a game being played on another device says so instead
  of starting quietly. (#154)
- **Copies kept before a save is replaced no longer push out its history.**
  The copy taken before a restore, a sync that replaces files, "keep theirs"
  or a branch switch counted against the game's limit of automatic
  snapshots, so a device that syncs often, or a few restores in a row,
  pruned the real ones. These copies now have a limit of their own: five
  per branch, never more than the automatic limit, here and in cloud
  backup. (#164)
- **A game played on a Mac is not synced while it runs.** OpenSave could not
  see running programs on macOS, so nothing held a game's sync back there.
  (#165)
- **"Keep theirs" waits until you close the game.** Chosen while the game ran
  on this device, it wrote the other device's save under the running game.
  It now asks you to close the game first, and the conflict stays open.
  (#165)
- **An untouched save no longer overwrites the other device's edit.** When
  the only difference from the last agreed save was files the other device
  had asked to delete, the direction of the sync fell back to file dates,
  and a copy here with a later date could be sent over the edit made there.
  (#165)
- **"Running now" in Track game lists games, not browsers or build tools.**
  A browser, an Office program, or a program in a folder named like build or
  root could be listed as a game being played, because its folder name
  matched a game in the catalogue. (#162)

### Changed

- **The scan finds more games.** It reads more of the save catalogue: a
  `**` in a save path matches folders at any depth, Documents is found where
  Windows keeps it (in OneDrive, for example), Heroic, Lutris and Bottles
  prefixes named after a game are searched, and so is Steam's library on a
  Mac. The catalogue built into the app is from November 18. (#166)
- **A game being played is not synced until you stop.** Its autosaves no
  longer go to your other devices one by one while you play, and a game
  running here never has a save written under it. When the session ends,
  the save as you left it is kept and synced once. (#117)
- **On Steam Deck, a game starts with its newest save.** The Game Mode
  plugin holds a game's launch until its save has synced, for up to 30
  seconds ("Wait for the save before starting", on by default), and tells
  OpenSave when you start and stop playing, so each session gets its "After
  playing" snapshot. (#109)

- **Games from your other devices set themselves up again.** 2.4.1 stopped
  another device from choosing folders on this one, and in doing so made
  many games wait on Home for you to pick a folder. Now a game arriving from
  another device is tracked by itself wherever this device can tell the
  folder is that game's save: where the save catalogue or Steam says the game
  keeps its saves here, even before you have played it (so a new PC fills
  itself in, saves in place before first launch), in an emulator's save
  folder, or a folder a scan has seen. The other device still chooses
  nothing.
- **Trust your own devices to choose folders.** For a folder this device
  can't recognise, such as one you tracked by hand on the other device, the
  game still waits on Home for you to place it. On Devices, "Trust it to
  choose folders" lets one of your own devices decide instead, as every
  device could before 2.4.1 (`opensave peers trust <device> on`). It is off
  until you turn it on, asks first, and goes when the device is unpaired.
- **Much faster with saves of many files.** Checking a 240,000-file save for
  changes went from 13–19 seconds to about 1.3, and a follow-up snapshot
  copies the unchanged files from the one before instead of compressing them
  again: 80 seconds became 9 for a 204,000-file save. (#25)
- **Less memory.** The app gives memory back sooner, with a soft limit of
  1 GB. (#28)
- **Each device keeps its own game settings.** Files the save catalogue
  marks as a game's settings — graphics, resolution and the like — are no
  longer synced between devices, so a handheld no longer gets a desktop's
  4K settings. They are still in every snapshot. A game's configuration tab
  lists them, and "Sync these settings between devices too" brings them
  back. (#84, #102)
- **Restoring a save of many files is faster, and shows its progress.**
  Files are written several at a time on an SSD, one at a time on a hard
  disk. (#55)
- **A faster database.** Large saves are recorded much faster, and the
  database file gives back space it no longer uses, a little after OpenSave
  starts. (#53)
- **No wait after the weekly save-catalogue download.** The next scan or
  tracked game used to spend about thirty seconds reading it first. (#74)
- **Clearer controller and keyboard navigation.** The selected control is
  marked by one ring drawn above everything, so a list or a card can no
  longer cut it off, and it slides from one control to the next as you
  move. It shows when you move with a controller or the keyboard, not after
  a click. A move now stays in the part of the window it starts in — the
  sidebar, the page, the title bar — and only crosses into another at its
  edge. (#101)
- **Faster after receiving a large save.** The snapshot taken once a save
  arrives from another device copies the files that did not change instead
  of compressing them all again; with a save of a quarter-million files the
  app sat at 100% for minutes. (#116)

### Added

- **Chinese, Simplified and Traditional,** throughout the app, with a
  Language choice in Settings → Appearance, which follows the system by
  default: Taiwan, Hong Kong and Macau get Traditional, the rest Simplified.
  Messages from the background service, such as the notes on automatic
  snapshots, are still in English. (#48, #77, #112, #124, #145, #152, #153,
  #158, #159, #160, #161, from #19 and #20)
- **Any accent colour.** The last swatch in Settings → Appearance opens a
  colour wheel. A colour you pick joins the swatches, up to eight of them,
  and text on it stays readable. Slate, which the wheel replaces, stays for
  anyone using it. (#157)
- **Track a game from the save catalogue.** "Track game" beside "Track
  folder" finds a game by name, by the program you pick, or one that is
  running, and tracks it with its name, cover and save folder. A folder
  inside one that is already tracked is refused, with an offer to link the
  two instead. The games running now are listed first. (#73, #126)
- **RetroDECK's saves are found by the scan,** wherever RetroDECK is
  installed, as EmuDeck's are. (#121, #129)
- **Rename a game.** A pencil beside a game's name on its page — or
  "Rename…" in its menu and Ctrl+K, or `opensave rename` — changes what this
  device calls it. Your other devices keep their own name, and syncing,
  snapshots and backups carry on as before. (#86)
- **Dismiss notifications.** Each new-save, update and offer notification
  under the bell has a × to dismiss it, and "Clear all" clears the earlier
  ones. Dismissed notifications stay dismissed on this device. (#96)

## [2.4.1] — 2026-10-02

A security update: please install it on every device. A paired device could
make the one it synced with track any folder and share it; now a game from
another device is only tracked by itself at a folder this one already knows
as a save folder, and requests for save data must be signed. Devices still on
2.3 need updating to keep syncing, and devices paired over the internet before
2.4.0 need to be paired again.

### Security

- **A paired device can no longer reach folders that aren't game saves
  (CVE-2026-103398).** When another device synced a game this one didn't
  have yet, OpenSave tracked it at whatever folder that device named, and
  then served that folder's files to it and accepted files into it. Only
  whole drives, profiles and system folders were refused, so a malicious or
  impersonated device could read or overwrite other files you can access.
  Now a game arriving from another device is tracked by itself only at a
  folder this device's own scan recognises as a save folder, or inside an
  emulator's save folder here. Anything else appears on Home as offered,
  for you to place in a folder you choose. Reported by mansurmavlankulov.
- **Requests for save data must now be signed with the key from pairing.**
  A device that had never signed a request, and pairings made over the
  internet before 2.4.0 (which never kept a key), were let through on their
  word or their network address. Both are now refused. **Update every
  device to 2.4.1**, and if two devices were paired over the internet before
  2.4.0, unpair them and pair them again. Unpairing still works without a
  signature, so an old pairing can always be cleared.

### Fixed

- **Restoring onto a new PC no longer holds a game back for nothing.** After
  a backup from the old PC was restored, giving one of a game's other save
  locations its folder on the new machine read as every file there deleted:
  the game was held back, asking whether that was meant, instead of fetching
  the files from your other devices. What a location held before now counts
  only from when it got the folder it has.
- **The first launch after boot no longer fails to reach OpenSave.** With a
  large library, starting up takes several seconds on a cold disk, and the
  window asked for OpenSave's address before there was one: it said it
  "can't reach OpenSave's background service at http://" and Retry worked.
  The window now waits for startup to finish. Reported with the cause
  pinned down in GitHub #17.
- **A game another device brings over gets a history here too.** A game
  tracked because a paired device synced it got no first snapshot and no
  watch. Where the save was already the same on both devices, as Steam Cloud
  often leaves them, nothing was ever pulled, so that device never had a
  snapshot of the game at all; and until the periodic check came round, a
  change made there was not sent on. It now gets both, as a game tracked by
  hand does (GitHub #16).
- **A save of a great many files no longer wears the machine down.** A
  device coming back online started a sync of every game once for each
  request it sent — some twenty at once — instead of once; a folder was walked
  again by everything that asked about it at the same moment, where they now
  share one walk; and hashing allocated a fresh buffer for every file, which
  for a Project Zomboid save of 238,000 files came to gigabytes per pass.
  2.4's hash cache had already stopped most of the re-reading behind the
  report (GitHub #15).

## [2.4.0] — 2026-09-30

Everything from the four 2.4 betas below, now stable. Coming from 2.3.1, it
is the biggest update OpenSave has had.

Saves that travel between your devices over the internet are sealed so that
only those two devices can read them — not the relay, and not anyone else who
has your room code — and each device shows, pairing by pairing, whether that
protection is on. Both devices need 2.4 for it, and an internet pairing made
on an earlier version has to be made again; the app tells you which.

Your saves are safer in ways that were hard to see from the outside. A deleted
save no longer comes back, an emptied save folder no longer empties your other
devices, "Keep both" keeps both, a conflict that was never there is no longer
raised, and snapshots are checked in the background and put back from their
cloud copies when they are damaged.

Around that, the app is new: a Home that says where your saves stand, an
Activity timeline, notifications, a library you can lay out and sort, a pause
button, keyboard and controller navigation, a light theme and accent colours,
Switch games named from your emulators, and a new Windows installer. There is
a Mac app for the first time.

Since the last beta: a cloud backup that fails is sent again, OpenSave notices
when another program answers on its port, and the relay's certificate error
names the likely cause.

One thing to know before you update: 2.3.1 cannot read what 2.4 writes. If
you might want to go back, copy the `.opensave` folder in your home folder
first.

### Fixed

- **A cloud backup that fails is sent again.** A snapshot whose upload failed
  — the network down, a name that would not resolve, a connection that
  stalled — was logged and forgotten, so the backup went without every
  snapshot taken while the network was out, unless someone pressed "Upload
  local snapshots" by hand. Failed uploads are now kept, and sent again once
  the cloud can be reached, a few at a time.
- **The relay's certificate error names the likely cause.** "Certificate
  signed by unknown authority" means something on the network is answering
  in the relay's place — a sign-in page, or a filter that inspects secure
  connections. The log used to suggest checking the clock, which fails
  differently.
- **OpenSave notices when another program is answering on its port.** On
  Windows, a program listening on 127.0.0.1 at OpenSave's port — often a
  hardware or vendor utility that comes with a driver or BIOS update — took
  every local connection meant for OpenSave, while OpenSave itself still
  started without complaint. The window then showed that program's answers as
  an OpenSave with nothing in it: no games, first-run settings, a blank device
  name, and "i is not iterable" from a scan, however often it was reinstalled.
  Nothing was lost; the window was simply not talking to OpenSave. It now
  checks that the port answers as itself and moves to a free one if not, and
  the window says plainly when something else answers rather than showing an
  empty library.

## [2.4.0-beta.4] — 2026-09-27

A beta mostly about conflicts, and one of them serious: if you sync between
devices and have ever answered a conflict with "Keep both", update.

Keep both no longer empties your saves. Answered on both devices, it moved
each onto the other's version, on a branch of its own; the two then followed
each other's branches, read the empty folders as every file deleted, and
passed that on. Both saves were left empty, their versions only in the
history. Keep both now does what it says: yours stays, and the other device's
is kept beside it on a branch. Two devices syncing a game at the same moment,
or a save read while the game was still writing it, no longer raise a
conflict that was never there. And a conflict can wait: "Decide later" puts
the question aside until you open the game.

A new install no longer calls cloud backup on when it has nowhere to send
anything, and the setup guide asks for it. Steam has changed how it answers
some App IDs, and OpenSave had begun calling well-known games — Elden Ring
among them — "not a Steam game"; it reads the answer properly again.

The game you are playing is marked on Home and in the sidebar, Launch starts
the program you set, and there are eighteen accent colours, with some
movement to go with them — which Settings → Appearance → Animations switches
off.

### Added

- **The game you are playing shows it.** While a tracked game is running,
  its tile on Home is outlined in green and says "In session" — and for how
  long, once it has been a minute — its name is green in the sidebar with
  a controller beside it, and its page says when the session began. It
  used to say "Playing now" in the colour of a sync, with a spinning sync
  icon, though nothing was syncing.
- **Eighteen accent colours.** Settings → Appearance adds red, amber, gold,
  yellow, lime, emerald, cyan, sky, indigo, purple, pink and slate to the
  six there were. The text on a light accent — a primary button, a badge,
  the tick in a checkbox — is drawn dark where white would not read, and
  the accent used as text on the page is deepened in the light theme and
  lifted in the dark one until it reads. The six there were look exactly
  as they did.
- **Movement that says what happened.** Buttons give a little when pressed.
  The notifications panel unfolds from the bell and folds back into it, its
  items arriving one after another, and the badge pops when its count
  changes. Dialogs and messages leave the way they came instead of
  vanishing, and the messages left close up rather than jumping. Pages
  cross-fade. The sidebar, the tab bars and the two- and three-way switches
  slide their mark to what you pick. And a game's tile shows a tick for a
  moment when a sync of it has finished. All of it follows Settings →
  Appearance → Animations, and the system's setting to reduce motion.

### Changed

- **A conflict can wait.** The question used to fill the window until it
  was answered, so nothing else could be looked at first — not even the
  game's own snapshots. "Decide later" (or Esc) puts it aside; nothing of
  that game syncs meanwhile, Home and the bell say it is waiting, and it
  comes back when the game is opened. The two sides are shown with the right
  device icons, a handheld as a handheld.
- **`opensave` says whether cloud backup is working.** The overview gains a
  `cloud` line: backing up, and to where; not set up; or off. `--json`
  carries `cloudEnabled`, `cloudReady` and `cloudProvider`.
- **Counts read as English.** "1 snapshot", "3 games" — no more
  "snapshot(s)", in the app or the command line. The status bar counts
  devices online rather than peers, as the rest of the app does.
- **A handheld looks like one.** A device set to "Handheld (ROG Ally / Legion
  Go)" showed as a computer on the Devices page; only a Steam Deck showed as
  a handheld.
- **Settings → Appearance lines its labels up across the top.**
- **Launch starts the program you set.** A game with an executable set is
  started with it, even when it also has a Steam App ID — which is often
  there only for its name and cover, and launched a different copy through
  Steam, or asked to install one. It starts in its own folder, where games
  look for their files, and a shortcut or batch file opens as a double-click
  would. Games with no program set still launch through Steam.
- **A game kept outside Steam learns how it is started.** Played once from
  its own folder — a copy in `D:\Games`, say — it remembers the program that
  ran, and Launch starts that from then on. The program is the one that ran
  for most of the session, not the small one that started it or the crash
  reporter beside it. Games Steam has installed are left to Steam, and a
  program you set yourself is never replaced.
- **Launch says when Steam does not have the game.** It used to open Steam,
  which offered to install it. Now it says the game is not installed in
  Steam here, and where it was found instead if it was. A program that has
  gone — uninstalled, a drive unplugged — is said to be gone.
- **"Not found on this PC".** A game with a Steam App ID that Steam here
  does not have, and that is in no folder games are kept in, says so on its
  page and in Activity — which is why it shows no play here — and offers no
  Launch. Only said when it is certain: a game with no App ID, or on a
  machine with no Steam, is never reported missing. `opensave status` says
  it too, and `--json` carries `installed`.

### Fixed

- **Answering a conflict with "Keep both" on both devices no longer empties
  both saves.** Keep both — the recommended answer — moved each device onto
  the other's version, on a branch named after the other device. The two
  then followed each other's branches, starting each one empty, and a sync
  read the empty folder as every file deleted here and deleted them on the
  other device too. Both versions were still in the history, but both saves
  were left empty. Keep both now does what it says: your version stays, the
  other device receives it, and theirs is kept here on a branch you can
  switch to. And a device following another onto a branch it has not got
  fetches that device's save rather than reading its own empty folder as a
  deletion — which switching branches by hand could also set off.
- **A save deleted the moment it arrives stays deleted.** A file that came
  from another device and was deleted here before that sync had finished was
  missing from the record of what the two devices share, so the next sync
  took the other device's copy for a new file and brought it back, instead
  of deleting it there. It showed up as a rare failure in the test suite
  under load.
- **Well-known games are no longer called "not a Steam game".** Steam has
  begun answering some App IDs under the id of an edition — Elden Ring's
  1245620 comes back as 2855530 — and OpenSave read only the id it asked
  about. The App ID field told people a correct number was wrong, and a scan
  could lose those games' names. The answer is now read by the app it says
  it is about.
- **Cloud backup is only called set up when it is.** A new install has cloud
  backup switched on with no folder or account chosen. Home showed it as
  "Local Folder", the setup guide counted it as done and never asked, and
  every snapshot was logged as "uploading" and then went nowhere. Home now
  says "Not set up" until a folder is chosen or an account signed in, the
  setup guide asks, and nothing claims to upload until there is somewhere to
  upload to.
- **Quitting as a game is tracked or a snapshot starts waits for it
  properly.** Shutdown waits for snapshots and cloud copies still being
  written, and one that started just as it began waiting was counted in a
  way that could be missed, or could crash the app on its way out.
- **Syncing a game from both devices at once no longer raises a conflict.**
  A device part-way through taking a sync was asked for its files by the
  other a moment later, and described a save half-way between two states —
  some files new, some old. The other device read that as the save having
  changed on both sides and asked which to keep, over a save only one of
  them had touched. It needed the two syncs to cross, which a new device's
  first sync meeting the other's own does. A device now finishes writing a
  save before it describes it; one still writing says so, and is asked
  again when it has finished (`opensave sync` counts it as queued).
- **A save taken while the game was still writing it no longer causes a
  conflict.** The other device pulled the half-written save; the game
  finished; and the next sync saw both sides changed. A device now
  remembers what it handed over, so the other holding exactly that is known
  to hold a state both had.
- **A device that simply has fewer of the same files is not asked about.**
  With no history between two devices, one holding part of the other's
  save — every file it has identical — was taken for a different save.
  It is behind, and is brought up to date. A device that deleted a file
  the two once shared, or changed one, still counts as having moved.
- **A new page opens at its top.** Moving between pages kept the scroll
  position, so Activity could open half-way down because Settings had been.
- **The Changelog no longer sits in one corner of a large window.** Full
  screen, it hugged the left edge with most of the window empty beside it;
  it is now a column of a readable width in the middle.
- **A save folder that cannot be read is no longer taken for an empty one.**
  When the folder itself could not be listed — its permissions refusing it,
  or it gone for a moment — it read as a folder with nothing in it. The game
  was then held back as if every save file had been deleted, and stopped
  syncing though its save was all there; and a sync that read it that way
  told the other device every file had been deleted, which deleted them
  there. Such a folder now fails to read, and nothing is synced or held
  until it can be.
- **An edit made on both devices to a game's second save folder is no
  longer lost.** When the other device's word that a sync had finished
  arrived late — after both edits — one device's change quietly replaced
  the other's, with no conflict raised. It is a conflict now, as it always
  should have been. Found by a test that failed only on a slow machine.
- **A file in a game's main save folder could be deleted because of its
  second one.** Files pulled into a second save folder were recorded as
  shared in the main folder too, so a file of the same name the game later
  wrote into its main folder — a `settings.ini` in both, say — read as one
  the other device had deleted, and was deleted. Each folder's files are
  now recorded against that folder.
- **A backup in a local or shared cloud folder is never half a backup.** It
  was copied in under its final name, so another device reading the same
  folder — a NAS, a synced folder — could list and restore one still being
  copied, and an interrupted copy stayed there looking whole. It now appears
  only once complete. Downloads work the same way: one that failed used to
  take the copy already on this device with it.
- **An edit to a game's second save folder no longer raises a conflict when
  only one device made it**, after the other device's word that it had
  taken the last change went missing.
- **A game installed without a launcher is seen being played.** A game kept
  in a Games folder at the root of a drive — `D:\Games\Elden Ring` — or in
  your own Games folder was never matched to its install, so playing it
  started no session. Those folders are now looked in.
- **A game started through a program of its own is seen being played.** Many
  games start with a small program that hands over to the real one and
  exits; with that one chosen as the game's program, the game was seen for
  a few seconds or not at all. Anything running from the chosen program's
  folder now counts.

## [2.4.0-beta.3] — 2026-09-26

The biggest beta yet, and the one that has been waiting as beta.3: it was
never published, so everything since beta.2 is here.

Your saves are safer. A save folder emptied by an uninstaller or a game
resetting itself no longer empties your other devices — the game is held back
until you say whether that was meant. Snapshots are checked in the background
and, with cloud backup on, a damaged one is put back from its cloud copy.
Older snapshots share the files they have in common, so a game with many save
slots takes a fraction of the room.

OpenSave tells you more. A bell keeps what happened and what is waiting on
you, and the same news reaches your desktop when the app is not in front. An
Activity timeline shows every sync, snapshot and play session, and where each
game was last played. Switch games are named and given covers from what your
emulators already know, and match across emulators and devices by title id.

It is easier to use: a Home that says where your saves stand, a library you
can lay out, filter and group, a pause button, keyboard shortcuts, controller
navigation, a light theme, and a Track folder that goes straight to the
folder picker. The Steam Deck panel and the command line catch up with all of
it.

A fix for a way a paired device could lose a save file: untracking a game
while a sync was still running, then tracking it again, could make
OpenSave send a deletion the other device never asked for. If you sync
between devices, update. And on Windows, a game's watch could freeze and
stop sending that game's saves on as they happened; it no longer does.

The Windows installer is new. Run it over an existing install and it asks
whether to reinstall or remove OpenSave; it can start OpenSave when it
finishes, and with Windows; it closes a running copy properly first; and it
matches the app. Sidebar cover art that failed to load once now comes back,
and `opensave install --uninstall` takes the command-line tool off again.

### Added

- **The Steam Deck panel catches up.** The Game Mode panel had not changed
  since August, and it showed. Now:
  - It says what a sync did: synced, already in sync, or why not — paused,
    held, or no other device online. "Sync all now" used to say "Sync
    started" even when nothing could sync.
  - It stays quiet when your other devices are simply off. With "Sync around
    gameplay" on, a Deck away from home used to report a failed sync at every
    game launch and exit.
  - Syncing can be paused and resumed from Game Mode, and the panel shows
    when it is paused.
  - An emptied save can be answered from Game Mode — put the files back, or
    delete them on your other devices too — and so can a conflict in one of
    a game's extra save folders. Both used to wait for Desktop Mode.
  - It counts devices online, not devices paired.
  - Every game has its cover, Switch games included.
  - "Start sync service" finds an `opensave-cli` installed with install.sh,
    in `~/.local/bin`, which Decky's own PATH leaves out; it used to find
    only the Flatpak.

  It is now version 2.4.0, like the app. It has still not been run on a
  Steam Deck by anyone who wrote it.

- **The command line catches up with the app.**
  - `opensave offers` lists the games your other devices sync that this one
    was set to ask about, and `offers place <game> <folder>` or `offers
    decline <game>` answers them. The setting could be turned on from the
    command line, but an offer could not be answered there, so those games
    never synced on a device without the app.
  - `opensave conflicts` also lists conflicts in a game's extra save folders
    (`--locations --json` for scripts), and `opensave resolve <game>
    keep-local|keep-remote --location <folder>` settles one; a game whose only
    conflict is in one folder needs no `--location`.
  - `opensave activity [<game>]` shows the Activity timeline: what came from
    and went to your other devices, snapshots, play and restores, by day.
  - `opensave sync` says what it did, and exits non-zero when nothing could
    sync (paused, or no other device online) or something failed. It used to
    print "Sync started" and exit 0 whatever happened.
  - The man page covers every command again; it had not been updated since
    August and was missing thirty-eight of them, the whole cloud section included.

- **Notifications on the desktop.** What OpenSave tells you in its window
  now also reaches you when the window is not in front — hidden in the tray,
  minimised, or behind something else: a save arriving from another device,
  a newer save brought from the cloud, a new game found, a device asking to
  pair, a conflict, an emptied save. On Windows it comes from OpenSave, with
  the game's cover across the top and its name, and clicking it opens that
  game (or the Devices page, for pairing); on Linux and macOS it is the
  system's own notification. Each follows the switch for its event, "Stay
  quiet while a full-screen game is running" holds them back over a game,
  and Settings → Notifications can turn them off. "Show me" there sends one
  to see.

- **Tracking a folder by hand goes straight to it.** "Track folder" opens the
  folder picker at once, and what you pick is then named — with a name
  suggested from the path: the game's own folder rather than "Saves" or a
  Steam account's number, and a Switch game's name as its emulator shows it.
  A single save file can be picked instead from the same step. A folder
  dropped on the window, the sidebar's +, and Ctrl+K go the same way.
  `opensave add <path>` names it the same way from the command line.
  "Auto-scan" is now "Scan saves", and is the highlighted button on Home.

- **Switch games by name and cover, not by Title ID.** A scan found each
  Switch save as "Citron Switch Emulator - Title ID: 0100F2C0115B6000".
  Now it is "The Legend of Zelda: Tears of the Kingdom", with its icon as the
  cover — read from what the emulators on this device already keep about
  every game in their list (the yuzu family's game-list cache, including
  Citron's and Eden's for ROM folders, and Ryujinx's game data), so nothing
  is looked up online and the name is the one the emulator shows. Games
  tracked under the old made-up name are renamed too; a name you typed is
  left alone. A game no emulator here has listed keeps its old name.

  A Switch game is also the same game everywhere now. It is tracked under its
  title id, so a save in Citron on a PC and in Eden on a Steam Deck sync with
  each other without linking them by hand, as do copies tracked before this
  under different names once both devices have this version. And a save arriving from another device goes into
  this device's own emulator profile: it used to land under the other
  install's profile id, a folder the emulator here never reads.

- **The setup guide can be brought back.** It greets a new install whose
  library starts empty; anyone who put it away, or set up before it
  existed, can show it again from Settings → Library or Ctrl+K ("Show the
  setup guide").

- **Notifications, in one place.** A bell in the title bar keeps everything
  worth telling you, with a count on it: what is waiting on you — a save
  that needs a decision, an emptied save, a device asking to pair, a newer
  save offered from the cloud, games found, a folder gone, a snapshot that
  cannot be restored, an update — and what happened lately, such as a save
  arriving from another device or brought from the cloud. What happened is
  unread until you have opened the bell; what waits on you stays until it
  is dealt with. Each one opens where it is dealt with. A save arriving from
  another device is also said in the corner — once in a while for each game,
  not at every save — and can be turned off in Settings → Notifications,
  where "Show me" plays through how each kind of notification appears.

- **Pause syncing from Home, and pick linked copies by their covers.** Home
  has a Pause syncing button beside Sync all — for 15 minutes, an hour,
  three hours or until you resume — which turns into Resume, with the time
  left, while the pause lasts. Linking a game's copies now shows every
  candidate by its cover art, with where each copy lives, instead of a list
  of names. The status card's shield, which looked like an antivirus, is a
  save icon now.

- **An activity timeline.** Activity now opens on what happened to your
  saves, game by game: where each game was last played — here or on which
  of your other devices — when it was last snapshotted and synced, and how
  long it has been played here; and below that every sync ("Got 3 files
  from Steam Deck"), snapshot, play session, restore and anything that
  needed you, grouped by day and filterable by game and by syncs,
  snapshots or play. "All activity" on Home opens it. The full technical log is one click away as
  before.

- **An emptied save folder asks before it empties your other devices.**
  When every save file of a game goes at once — an uninstaller, a game
  resetting its saves, the wrong folder cleared — syncing that used to
  delete the files on every other device too. Now the game is held back
  instead: nothing is synced, your other devices keep their copies, and the
  game's page asks. "Put them back" restores them from the newest snapshot
  that has them, and fetches anything newer from your other devices;
  "Delete them on my other devices too" lets the deletion go, each device
  keeping a snapshot first. Putting the files back by hand ends the question
  too. A device also no longer takes another's empty folder as every file
  deleted unless it was confirmed there, which covers a device on an older
  version. `opensave emptied` lists and answers the same.

- **Snapshots take far less room when a game keeps many save files.**
  Every snapshot used to be a complete copy of the save, so a game with
  twenty save slots that changed one between snapshots stored all twenty
  again each time. Now older snapshots keep the files they have in common
  once: in the background every few hours, each large file an older
  snapshot holds is kept a single time per game and shared by every
  snapshot that holds it. Nothing else changes — restoring, browsing a
  snapshot's files, comparing, uploading to the cloud, sending to another
  device and exporting all get the complete snapshot back, exactly as it was
  taken, and what leaves this device is the same as before. The newest
  snapshot of each branch and every pinned one keep complete copies of their
  own, a snapshot is only changed over once the shared version has been read
  back and found identical, and the daily check reads every shared file back
  against its checksum. Settings → Storage and `opensave storage` show what
  the snapshots take on disk and what sharing saves; "Share now" and
  `opensave storage --compact` do it straight away.

- **Snapshots are checked, so a backup is known to work before it is
  needed.** Once a week OpenSave reads every snapshot back in full and
  compares each file with its checksum, and it does the same before any
  restore — so a damaged archive is refused before the save folder is
  touched, rather than found half-way through putting a save back. A
  damaged snapshot is marked on its game's page and said on Home and
  behind the bell. Settings → Storage shows when they were last checked,
  can check now, and sets how often it happens by itself — every day to
  every month, or never — as can `opensave verify` and
  `opensave config set verify-every`.

- **A snapshot that cannot be restored can be fixed, or let go.** With
  cloud backup on, each snapshot was uploaded as it was taken, so a check
  that finds an archive deleted or damaged fetches the cloud's copy, checks
  it and puts it back by itself. What has no copy anywhere is listed by
  game in Settings → Storage, with "Look for copies in the cloud" to try
  again and "Remove them from the history" to drop the records of saves
  that no longer exist; `opensave verify --repair` and `--remove-damaged`
  do the same.

- **Play sessions.** OpenSave notices when a tracked game is running — by
  its launch program, its Steam install folder, or, on Linux and the Steam
  Deck, the Steam app it was started for — and when it closes, the save as
  you left it is kept as a snapshot named for the session ("After playing
  (1 h 12 min)") and sent on to your other devices. Nothing is taken when the
  save did not change; the watcher's own snapshot of the last save is named
  for the session rather than copied. Games show "Playing now", when they
  were last played and for how long in all, and the library can be sorted
  by recently played. `opensave wrap <game> -- <command>` runs a game the way
  Ludusavi's wrap does — the newest save from your other devices first, the
  snapshot and sync after — for a game's Steam launch options:
  `opensave wrap hades -- %command%`. `opensave sessions` lists what was
  played and when.

- **Your other devices' newer saves come to you through the cloud.** Cloud
  backup used to be one-way: every device uploaded its snapshots, and none
  ever looked at the others'. So the thing a cloud copy is best at — getting
  a save onto one machine while the one that made it is switched off — only
  happened if you opened the cloud screen and knew to look. OpenSave now
  checks when it starts and every few minutes after. A newer save from
  another device that carries on from the one you have, when you haven't
  played here since, is put in place on its own, the way syncing between
  two devices that are both on already works. Anything else — both devices
  played, or you'd rather decide — is asked about in a card that says which
  device and when, with this device's save kept as a snapshot if you take
  the other one. The terminal has the same: `opensave cloud check`, `take`
  and `skip`. It can be switched off in Settings. Asked for in GitHub
  issue #12.

  Each device keeps a small note beside its backups saying which snapshot
  is its current save, because "the newest backup" is not always the newest
  save: a device keeps a copy of its save before replacing it, and that copy
  is dated after the save that replaced it. Older versions ignore the notes.

- **Choose how your library looks, and filter it.** Games can be shown as
  wide banners or as tall box art, as many to a row as fit or a number you
  set, small, medium or large — from Settings → General or the View button
  on the library, applied as you choose. A game with no tall art shows its
  banner whole rather than a cropped strip of it. The library can be
  searched by name and narrowed to games that need attention, are syncing,
  have auto-sync off or have no snapshot yet; only the filters that would
  narrow it are shown. It can be sorted by name, recently changed, recently
  synced, needs attention first, most snapshots, most space or recently
  added, and any of those turned around with the button beside it.

- **Hold a game down to select it.** A long press on a game in the library
  starts selecting, with that game picked — as does Ctrl-click; while
  selecting, a click adds or removes a game, Shift-click takes in the run
  from the last one picked, and Escape stops. The selected games can be
  snapshotted, synced or added to Favourites together, as well as untracked.

- **Favourites and collections.** Star a game from its page or its menu,
  or group games into collections of your own ("Playing now",
  "Roguelikes") from Collections… in the menu. Each shows as a chip beside
  the library's filters, and combines with them. Collections are kept on
  each device and change nothing about how a game syncs. In the terminal:
  `opensave collection list|create|rename|delete|add|remove`.

- **See where the space goes.** Settings → Storage → Space used: how much
  each game's snapshots take, the biggest snapshots (deletable from there),
  free space on the drive, and exactly what Clean up now would free — worked
  out by the same rules the clean-up uses. `opensave storage` shows the
  same. The button that used to be called Clean up now, under the default
  limits, is now "Apply these limits to every game", which is what it did.

- **A more useful tray menu.** Its first line says where things stand — a
  game waiting on a decision, a pause and how long it has left, what is
  syncing, or how many games are watched — and Recent activity shows the
  last few things that went through or went wrong. New: Snapshot every game
  now, before a reinstall or anything risky (also `opensave snapshot --all`
  and in Ctrl+K), and Pause syncing / Resume syncing.

- **Transfers.** The status bar's Transfers button shows what is moving
  between your devices right now — which game, which device, which way,
  how far along and how fast — and the last transfers with whether each went
  through. The same with `opensave transfers`.

- **Choose what interrupts you.** Settings → General → Notifications: the
  chime and the window coming to the front for pairing requests and
  conflicts, and the messages for saves brought from the cloud and newly
  found games, each on or off. On Windows, OpenSave also stays quiet while a
  full-screen game or presentation has the screen; whatever it was waits on
  screen for when you come back.

- **Getting started.** A new installation shows three steps on Home — find
  your saves, add your other devices, back up to the cloud — each ticked
  off when it is actually done, wherever you did it. Steps can be skipped
  and the guide put away. Existing installations don't see it.

- **Drop a folder to track it.** Drag a save folder onto the window and the
  Track card opens with it filled in and its name guessed from the folder.

- **Pause syncing.** For 15 minutes, an hour, three hours or until you
  resume — from the status bar, Ctrl+K, or `opensave pause 1h` and
  `opensave resume`. While paused, no save moves between this device and
  any other, in either direction, and nothing goes to or comes from the
  cloud backup; snapshots are still taken. Your other devices see this one
  as paused rather than failing, and when the pause ends everything catches
  up on its own, cloud copies included. A pause ends when OpenSave
  restarts, so one can't be forgotten for days.

- **Compare two snapshots.** The compare button on any snapshot shows which
  files differ between it and the one before — or any other two you pick —
  file by file, with sizes: what a session changed, or which of two saves is
  the one from before the boss. Instant however large the save, since it
  reads the archives' own file lists. `opensave snapshot-diff` does the same.
  Sizes under a kilobyte are now shown in bytes rather than "0.0 KB".

- **See what a restore will do before it does it.** Restoring a snapshot
  now shows, file by file, what changes, what comes back and what goes,
  with sizes — or that your save already matches it. The same from the
  terminal: `opensave rollback <game> <snapshot> --dry-run`.

- **Pin a snapshot, and write a note on it.** A pinned snapshot is kept
  through everything automatic — the per-game limits, the age rule, the
  clean-up of old conflict branches — and doesn't use up a place under the
  limits either. It can still be deleted by hand, which says it is pinned
  first. A note is your own words about a snapshot ("good run, before the
  boss"), shown under it; it doesn't replace the reason OpenSave gives for
  taking it. On the game's Snapshots tab, and in the terminal:
  `opensave snapshot-pin`, `snapshot-unpin` and `snapshot-note`, with
  `opensave snapshots` showing both.

- **Right-click a game.** In the library or the sidebar: open it, sync it,
  take a snapshot, launch it, open its save folder, put back its latest
  snapshot, or stop tracking it. The menu key on the keyboard opens it too.
  The game stays outlined while its menu is open, so it is plain which one
  the menu is for, and a game you point at in the library lifts off the page.

- **Keyboard shortcuts.** Ctrl+K opens a quick switcher: type part of a
  game's name, a page or an action — "snap hades" takes a snapshot of Hades
  — and press Enter. Ctrl+F searches whatever is in front (a dialog, the
  page, or else the library in the sidebar); Ctrl+1 to Ctrl+6 go to the
  pages in the sidebar; Shift+F10 opens the menu for the focused game; and
  ? lists them all. Dialogs now take the keyboard when they open, so Escape
  closes one straight away. Ctrl+K also finds a snapshot by its note or the
  comment you gave it — "boss" finds "Before the final boss" — and opens its
  game with that snapshot marked. In the library, the arrow keys move
  between games as they are laid out, and Home and End go to either end.

- **Use it with a controller.** On a Steam Deck, a handheld, or a PC with a
  gamepad, the D-pad or left stick moves to the nearest control in the
  direction pressed, A presses it, B closes what is open or goes back, X
  opens a game's menu, Y or Start opens Ctrl+K, and the shoulder buttons
  change page. The arrow keys do the same, for a Deck in desktop mode where
  Steam turns the D-pad into them. It turns itself on the first time a
  controller is used and on a device set up as a Steam Deck or handheld;
  Settings → Appearance → Controller turns it on or off for good.

- **Undo instead of "Are you sure?"** Stopping tracking a game (one or a
  selection), declining a game another device offered, excluding a scan
  result and removing a save location no longer ask first. They happen as
  far as the screen shows, with an Undo button for a few seconds, and are
  carried out when those seconds are up. Deleting a snapshot or a branch,
  unpairing a device and restoring still ask, since those cannot wait or be
  taken back. After stopping tracking a game with cloud backup on, deleting
  its cloud snapshots is offered in the same way rather than asked in a
  dialog that arrived seconds later.

- **A light theme, an accent colour, a size, and animations.** Settings →
  General → Appearance: dark, light or matching the system; one of six
  accent colours; the whole app drawn at 90% to 125%; and small movements as
  pages, dialogs and the library come into view, which one switch turns off
  (and which stay off while Windows asks apps to reduce motion — spinners
  keep turning either way). Kept per device and applied as you choose.

- **New games are noticed without you scanning.** The save scan used to run
  only when you pressed the button, so a game installed since sat untracked
  — no snapshots, nothing synced — until you thought to scan again. OpenSave
  now scans in the background, a few minutes after it starts and every hour,
  and tells you when it finds a game with saves it hasn't seen before. It
  never tracks anything on its own: Review opens the scan and you choose.
  The first background scan takes stock quietly, so games you chose not to
  track aren't announced. It can be switched off in Settings.

- **`opensave install --uninstall`.** It removes what `opensave install` —
  or `install.ps1` — put on this computer: the program, the `os` and
  `opensave-cli` shortcuts, and the entry on your PATH. Your snapshots and
  settings are left alone. It asks first; with no terminal to ask in, it
  refuses unless given `--yes`. The Windows uninstaller offers to run it.

### Changed

- **Settings save themselves.** There is no Save button to forget: a switch
  or a choice is saved as you make it, and typed text when you leave the box
  or press Enter. Only what you changed is sent, so a setting changed
  somewhere else while the page was open is not put back. A value OpenSave
  can't accept — an unencrypted relay address, say — is marked, with the
  reason, and stays unsaved until you fix it without holding up anything
  else. On Cloud Backup the two switches work the same way; the provider and
  its details still have a button, which appears once there is something to
  save, because a provider half filled in is not one to start backing up to.

- **A cleaner look.** The emoji used as icons are replaced by one set of line
  icons, drawn in the app's colours rather than the system's; buttons are
  filled rather than outlined, with the one that matters on each screen in
  the accent colour; the selected tab is underlined instead of a bright
  white pill; on/off settings are switches and ticks are square, so the two
  no longer look alike. Faint text — dates, hints, labels — is brighter, and
  the longest hints show their first sentence with the rest a click away.
  While the app is still receiving your library it shows the shape of the
  page rather than the word Loading.

- **Home says where your saves stand.** The three counters at the top —
  games tracked, devices online, syncs running — read 0 most of the time
  and never said the thing you open the app to check. They are now one
  card: every game backed up, or which game needs a decision, or what is
  syncing, with the devices, the cloud backup and the latest snapshot
  beside it. Each game's card says the same for that game — synced when,
  syncing, needs a decision, or auto-sync off — quietly when all is well,
  and in colour only when it is worth a look; the green dot that sat on
  every card is gone. The status bar says when the app has lost touch with
  its background service instead of showing a grey dot. Along the foot of
  the card, the latest things that happened to your saves — snapshots,
  safety copies, syncs, each one click from its game — as many as fit on a
  row; the card also says how much space the snapshots take, and opens
  Settings → Storage from there, and warns when the drive they are kept on
  has less than 1 GB free. The View menu can hide the activity.
  Explicit cover art is blurred in the library as it already was in the
  sidebar.

- **Snapshots are listed by when and why.** Each was titled with its ID —
  `snap_1790235804433` — and every row looked the same, including the
  copies OpenSave keeps just before a sync or a restore replaces your save,
  which are the ones you want after something went wrong. The list is now
  grouped by day and led by the time; each row says why the snapshot exists
  (the save changed, you took it, or a safety copy before a sync or restore)
  with safety copies and your own marked out, and the newest is labelled.
  Restore is no longer the loudest button on every row, and Delete stays
  quiet until you point at it.

- **Activity reads like a feed.** It showed the daemon's log as written —
  monospace, oldest first, every routine line — so the one warning that
  mattered sat among dozens about uploads and watched folders. It now shows
  the newest first, by day, leaving out the routine unless you ask for
  everything; problems have their own filter and count, there is a search,
  and a game named in an entry is a link to it. The log exactly as written
  is one switch away, and Copy puts what is shown on the clipboard for a
  bug report.

- **Cloud settings are all on the Cloud Backup page.** Backing up every
  snapshot, bringing newer saves from your other devices and the Drive
  folder ID were under Settings → Sync, and the Cloud Backup page said so
  in a note. They are now on that page, under the provider, saved with it.

- **Snapshots take less room.** Every file went into a snapshot
  uncompressed, on the theory that saves are already compressed or small.
  Plenty are neither — JSON, XML, an engine's own uncompressed format — and
  every snapshot is a whole copy, so those cost several times their size for
  every version kept, on your disk and in your cloud backup. Each file is now
  compressed if a quick test shows it compresses, and stored as before if it
  doesn't, so saves that are already compressed cost no extra time. Older
  versions restore the new snapshots as they always have.

- **The Windows installer asks what you want, and looks like the app.** Run
  it when OpenSave is already installed and it says so, and offers the two
  things you might have opened it for: install this version over the top, or
  remove OpenSave from the computer. It used to reinstall silently, and
  someone who downloaded it to uninstall had no way in at all.

  Two checkboxes on the last page: start OpenSave now, and start it when
  Windows starts. The second writes the same setting the app's own Settings
  screen does, and the app picks it up, so the two never disagree.

  It also closes a running OpenSave before touching anything — asking it to
  shut down properly rather than killing it, since this is an app that writes
  a database and zips save archives, and a snapshot interrupted halfway is
  not a snapshot. Installing over a running copy used to leave files it could
  not replace.

  And it is dark, in the app's own colours, with the app's icon. It also
  shows which version it is installing, down to the beta. Every beta used
  to call itself plain 2.4.0, there and in Installed apps.

### Fixed

- **The Mac app opens.** macOS called 2.4.0-beta.2's app "damaged" and
  offered only the Trash, and it was right: the app's Info.plist was not
  valid (an "&" in the copyright line, written into it unescaped), and
  nothing in the app was signed, not even with the free signature every
  download needs. Both are fixed, and the build now refuses to publish a Mac
  app with either problem. macOS asks about it instead, and you can allow it
  under System Settings > Privacy & Security. The command-line tools for Mac
  are signed the same way.

- **Exports and imports follow linked copies and missing folders.** A
  backup made before two copies of a game were linked now imports into the
  game they became — it was skipped as untracked, or with "overwrite"
  tracked all over again beside the linked one. And a game whose save
  folder is missing or empty is exported from its newest snapshot, instead
  of being skipped or written as an empty save that "overwrite" would then
  restore over another device's.

- **Deleting several files no longer stops a game syncing with a false
  conflict.** A device's deletions reach another one file at a time, and a
  sync of the other device's own could land between two of them — see its
  save part-way through, take that for a change of its own, and stop on a
  conflict nobody caused until it was resolved by hand. The other device
  now remembers the deletions it was asked to make, and a save that differs
  from the last agreed one only by those is not a change of its own: the
  sync carries on and finishes the deletions.

- **Covers in the sidebar and the scan show again, for good.** Both could
  show a game's initials instead of its art for days at a time, while the
  art was sitting on disk and the library beside them showed it. The app
  loads each cover two ways — as a plain image, and by fetching it so it can
  tell an explicit cover to blur — and the browser kept one copy of each
  for a week. The plain image's copy lacks what a fetch needs, so every
  fetch of that cover after it failed, retries included. Covers are now
  marked so the two never share a copy, and a retry skips the cached one,
  which clears any left from before.

- **The cloud browser shows covers.** Its tiles used the Steam address
  stored for each game, which the app cannot reliably load and which is
  empty for a game with no App ID, so most tiles showed only a name while
  the library beside them had every cover. They now get their art the way
  the library does.

- Home showed its first-run welcome for a moment on every launch, before
  your library arrived.

- The explanation under a switch in Settings was printed as large and as
  bright as the setting itself. The encryption badges on the Devices page
  and the Steam App ID check were drawn in colours meant for a light
  background, and were hard to read on the dark one.

- **Unpairing a device reaches it, even when it was off at the time.**
  Unpairing tells the other device once. If it was asleep, or the relay
  connection was reconnecting, it never heard — and it went on listing this
  device as paired indefinitely, trying to sync and being turned away,
  because the fallback it would have heard is refused between devices that
  have authenticated. The goodbye is now repeated, signed as before, the
  next time that device turns up, until it answers. Separately, an unpair
  that did arrive could be undone a moment later: the other device, busy
  recording that this one was online, wrote the pairing straight back. It
  no longer does.

- Saving Settings could undo a cloud backup change made since the page
  was opened — switching cloud backup back on, for one — because it sent
  its own copy of the cloud settings back with everything else. It no
  longer sends them.

- Windows paths in Activity and in error messages are shown as they are,
  rather than with every backslash doubled (`D:\\Games\\Saves`).

- **Heroic games on an SD card or another drive are found.** Scanning
  looked for Wine prefixes only under your home folder, and Heroic asks where
  to install — so on a Steam Deck with games on the SD card, or a desktop
  with a second disk, their saves were never offered. OpenSave now reads
  where Heroic says each game's prefix is, and also looks in the usual
  launcher folders on every mounted drive, including both ways SteamOS has
  mounted SD cards.

- **The cloud screens saw only the first page of your backups.** Google
  Drive answers a listing a hundred files at a time, and OpenSave read one
  page — so past a hundred snapshots the cloud screens showed an arbitrary
  hundred, a restore could not find the rest, and `opensave cloud push`
  uploaded again what it could not see, which on Drive makes duplicates.
  Dropbox and OneDrive paged the same way at their own sizes. Every page is
  read now.

- `opensave cloud restore` said the backup "landed as a snapshot" to roll
  back to. It restores it over the live save, keeping the one it replaces;
  it now says so.

- **A slow answer from the daemon is no longer reported as no daemon.** A
  terminal command that timed out said the daemon wasn't reachable and to
  start it — while it was running, busy doing what was asked. It now says
  the daemon did not answer in time.

- A game could go on showing as syncing on the other device after the sync
  had finished. The progress reports sent between devices on the same
  network each went on their own, so a quick sync's "started" could arrive
  after its "finished". They now arrive in the order they were sent.

- **A save folder that went missing could wipe the save on your other
  devices.** When a tracked save folder disappeared — deleted, moved by a
  reinstall, on a drive or SD card not plugged in — OpenSave made it again,
  empty, the next time it started, and the next sync read every file in it
  as deleted and deleted them on your paired devices too. A missing folder is
  now left missing: the game says "Save folder missing" on Home, on its page
  and in `opensave status`, nothing is watched or synced for it, and it is
  picked up again within a minute of coming back. Found by testing what a
  restart does to a folder that has gone.

- **Linking two copies of a game kept only one copy's history.** Linking
  merges one tracked copy into another, and the merged copy's snapshots went
  with its entry — gone from the app, while their files stayed on disk where
  nothing listed, restored or cleaned them up. They now move to the game they
  were linked into, on a branch named after the merged copy, and can be
  restored from there. Its place in Favourites and collections moves too.

- **Files you told OpenSave not to sync stayed yours only between paired
  devices.** A save brought from another device through the cloud —
  automatically, from an offer, or restored from the cloud browser — and a
  backup file imported over a game put the other device's snapshot in place
  whole, so a file this device ignores (its graphics settings, say) became
  the other device's copy, or was deleted when that device had none. Those
  files are now left exactly as they were. Restoring one of this device's
  own snapshots still puts back everything, as the preview shows.

- **Quitting could hang on Windows after a game wrote a lot at once.** A
  burst of writes can overflow the folder watcher's buffer, and if the watch
  was stopped then — quitting, untracking — the file-watching library lost
  its own request to close and waited for it forever, so the app never
  exited. The watcher now takes what the library is holding before closing
  it, and gives up after five seconds regardless. Found as a test that hung
  for 45 minutes, and reproduced on demand.

- `opensave snapshot <game> -m "before the boss"` titled the snapshot
  "-m before the boss". `-m` and `--message` are now taken the way git
  takes them; the comment can still be given without either.

- `opensave backup export` and `import` wait for the daemon to finish. They
  gave up after 30 seconds like any quick command, so a large library was
  reported as the daemon not answering while it carried on writing the file.

- `opensave add` no longer logs "could not watch" for every game it adds
  while the app is running. The command's own short-lived daemon was never
  going to watch the game — the running one does, and did.

- **A peer could lose a file when a game was untracked and tracked again.**
  Untracking clears everything a game had agreed with its paired devices —
  which files both sides hold, what they last converged on. A sync already
  in flight could write some of that back a moment later, because the write
  is an upsert and nothing asked whether the game was still tracked. Track
  the same folder again and it produces the same id, so the game returned
  holding a record from its previous life: anything removed from the folder
  while it was untracked then read as a deletion to send, and the other
  device — which had done nothing — lost the file. Writes that would create
  such a record for a game that is not tracked are now refused at the one
  statement they all go through. Found in a CI run on Windows and then
  reproduced on demand.

- **On Windows, a game's watch could freeze for good.** When a new folder
  appeared in a save folder with more changes right behind it — a new
  profile folder and the files written into it — the watcher could end up
  waiting on itself. From then on that game's saves were no longer
  snapshotted or sent to your other devices as they happened; the
  fifteen-minute check still found them, late. Starting to watch a large
  save folder while a game was busy writing to it could hang the same way,
  and since OpenSave starts its watches one after another, startup stalled
  there. Both came from asking Windows to watch a folder from the one place
  that had to keep reading its changes. Found by a test that failed on
  Windows two runs in five.

- **`opensave install` no longer replaces someone else's `os` command.** It
  puts a short `os` command next to the program, and if a file by that name
  was already there it was overwritten, whatever it was. One that is not
  OpenSave's is now left where it is, and the install says so.
  `install.ps1` already worked this way.

- **Cover art that failed to load once now comes back.** A cover was asked
  for exactly once: if that request did not arrive — the daemon still
  starting, a dropped connection, a first fetch that had to reach the
  network — the game showed its initials for the rest of the session, with
  the picture sitting in the daemon's cache the whole time. Because every
  tile asks in the same moment, they all failed together, which made it look
  like artwork in the sidebar was something nobody had built. It is asked for
  again now, a few times, backing off. A game that genuinely has no cover is
  still asked only once.

- **Uninstalling leaves less behind.** It now removes the start-with-Windows
  entry, which otherwise had Windows trying to launch a program that was no
  longer there at every boot. It offers to remove the command-line tool as
  well, if `opensave install` put one on this machine, and to delete your
  snapshots and settings - defaulting to keeping them, and keeping them
  without asking when it runs silently. Your games' own save files are never
  touched either way.

## [2.4.0-beta.2] — 2026-09-22

Two things the first beta still let a relay room see are now sealed too:
the folder your saves live in — which on Windows begins with your account
name — no longer travels with every sync request, and a device no longer
announces the full list of games it tracks to everyone holding the room
code. If you tested beta.1 over the internet, update.

Each game now says when it was last confirmed the same on each of your
devices, in the app and in `opensave status`, so "is my Deck up to date?"
has an answer. The terminal shows the encryption state of each pairing the
way the app does, `install.sh` can uninstall what it installed, and the
"auto-delete old backups" setting — which has been in Settings for a long
time doing nothing — now does what it says. A macOS build is attached for
the first time.

### Security

- **The save folder's path no longer travels in the clear.** Every manifest
  request carried the game's name and its full local save path as query
  parameters on the route — and the route is the one part of a relayed
  message that has to stay readable, so the receiving device can tell what
  is being asked. On a real machine that path begins with the account name.
  The save bytes beside it were sealed; this was not. It travels in the
  sealed body now. Found by sitting a third socket in a relay room and
  reading what it was handed — there is a runnable demonstration of that in
  `e2e/wire_demo_test.go` for anyone who would rather see it than be told.

- **Your game list is no longer announced to the room.** Every time a device
  said hello, and again every thirty seconds after, it sent everyone holding
  the room code a map of every game it tracks: the id, the active branch,
  the latest snapshot and the manifest hash. Presence is the one message that
  cannot be sealed — it is how devices find each other before any key exists
  — so this went out in the clear, to devices you never paired with, and
  nothing on the receiving end ever read it. Branch names are typed by you,
  which made this the last piece of personal data still visible on the wire.
  Gone, along with the timer that re-hashed every tracked save to keep it
  fresh. What a relay room can still see is the id of a game while it is
  actually being synced, because the request has to name what it is asking
  for. The eavesdropper test now checks presence for this too.

### Fixed

- **"Auto-delete old backups" now deletes old backups.** The setting has
  been in Settings, with a retention period, since the app was rewritten —
  and nothing read it. Ticking it changed a row in the database and
  nothing else. It now does what it says: the snapshots OpenSave took on
  its own (before a sync replaced files, when a game saved, at a conflict)
  that are older than the chosen period are removed, shortly after start
  and every few hours, and at once when the setting is switched on.
  Snapshots you took yourself are never deleted by age, and neither is the
  newest one on any branch, however old — a game you have not played in a
  year keeps its one copy. `opensave prune` applies the same rule when the
  setting is on. The label now says "automatic snapshots" rather than
  "pre-sync backups", because that is what they are.

- `opensave help` now lists `pair <node id>` beside `pair <host>`; the relay
  form was only mentioned inside `opensave pair` itself.

- **macOS downloads are on the releases page.** The macOS build has been
  made and checked on every release since August; the publish step's file
  list was never updated to attach it, so `SHA256SUMS` named three files
  nobody could download and `install.sh` on a Mac failed at the download.
  The `.dmg` and both tarballs are attached now, and a release refuses to
  publish at all if any platform's build is missing rather than quietly
  shipping without it. The build is not signed: macOS will ask you to allow
  it under Privacy & Security the first time. Separately, the Debian and RPM
  package names in `SHA256SUMS` now match what GitHub actually publishes
  (it rewrites the `~` in a pre-release version to `.`), so the checksums
  can be looked up.

- **Tracking a game at the moment another device syncs it here no longer
  fails with a database error.** Track "Game One" on the Deck while the
  desktop's sync of Game One arrives, and the two create the game at the
  same instant; the loser used to see "UNIQUE constraint failed: games.id
  (1555)". It now says what happened — the other device added it, and
  where it was put — so you can move its save path if the guessed folder
  is not yours.

### Added

- **Each game says when it last synced with each device.** "Is my Deck up
  to date with this save?" had no answer anywhere in the app: the one
  last-synced time was per device, across every game, so the game that was
  skipped read as fresh as the two that moved. Now a game's page lists every
  paired device with the moment that device was last confirmed to hold the
  same save — "Steam Deck synced 4 min ago", or "never synced", which is the
  line that explains why a save is not on the other machine. The shelf shows
  the most recent device per game. `opensave status` prints the same lines,
  and its `--json` carries the raw stamps as `lastSyncedWith`.

  The time moves on either side of a sync: when this device runs one, and
  when the other device runs one and this side confirms the match, so the
  window is told without anyone pressing anything. A device that does not
  hold a game — untracked there, or waiting to be told where to keep it — is
  not stamped for it, even though the two devices did talk.

- **`opensave peers` shows whether each pairing is encrypted.** The same four
  states the app shows — encrypted, encrypting shortly, not encrypted, direct
  — from the same rule, so a terminal user on a Steam Deck in Game Mode is not
  the one person who cannot see the thing this release is about. A pairing
  that needs to be made again is named, with the two commands that do it.
  `--json` carries the raw fields and the pairing fingerprint for scripts.

  Along the way: devices in your relay room are listed under their own
  heading with their ids, instead of nameless under "Found on this network"
  with a port that meant nothing; a device you are already paired with is no
  longer offered as one to pair; and `opensave pair <node id>` now pairs
  through the relay, where it used to look for a machine on the LAN called
  "node_…" and report that it could not be reached.

- **`install.sh --uninstall` on Linux and SteamOS.** The installer can now
  reverse itself: it stops the daemon, removes the binaries and aliases, the
  user service, the autostart entry and the PATH line it added — and only the
  ones that are OpenSave's, so a command of your own that happens to be called
  `os` is left alone. It never touches `~/.opensave` — your settings, pairings
  and every local backup stay where they are. To remove those too, `--purge`
  says what it will delete, counts the backup files, and makes you type a
  confirmation; piped from `curl` with no terminal to confirm on, it refuses.
  Requested in #13.

## [2.4.0-beta.1] — 2026-09-14

Saves that travel between your devices over the internet are now sealed so
that only those two devices can read them — not the relay, and not anyone
else you have shared a room code with — and each device shows you, pairing by
pairing, whether that protection is on.

Underneath, a run of faults that were hard to see from the outside is fixed:
a deleted save that could come back, a game whose sync could fall silent over
one unreadable file, a watched folder that could drift and never recover, and
a game re-tracked on one device losing its folder on the other. Before any of
it shipped, a security review closed the doors it found.

Both devices need this version for the encryption, and internet pairings
made on earlier versions need to be made again — the app tells you which.

### Added

- **Every paired device now says whether what you sync with it is
  encrypted.** Encryption over a relay depends on a key the two devices
  exchange while pairing, and until this version pairing over a relay threw
  that key away — so an encrypted pairing and an unencrypted one looked exactly
  alike, on the screen that tells you the relay cannot read your saves. Each
  device in the list now carries its own state, the room panel sums it up when
  you join, and a pairing that has no key offers the one thing that fixes it.
  Devices on your local network are shown as what they are — a direct
  connection that never touches a relay — rather than as a failure to encrypt.

  The badge is computed from the same condition the sending code uses, so it
  cannot claim a protection that is not actually being applied.

- **Self-hosting a relay now asks instead of expecting flags.** Run
  `install-relay.sh` with no options on a terminal and it walks through the
  domain name, the port, cover art and Google Drive sign-in, explaining what
  each is for and why you might skip it, then shows a summary before changing
  anything. Nothing is echoed while you type a key. Every answer is still a
  flag for anyone scripting it, and piping the script into `bash` never
  triggers the questions — stdin there is the script itself.

- **Hosting a relay from the app opens the port for you.** Ticking "host a WAN
  relay" now asks the router for a port forward over UPnP and reports the
  address it got back, instead of telling you to configure the router
  yourself. Unticking it, or quitting, withdraws the mapping — a hole left
  open by a checkbox someone has since unticked is one they would never find
  again. The mapping is taken on a one-hour lease and renewed while hosting
  continues, so a crash or a reinstall cleans itself up rather than leaving
  the port open on your router indefinitely; routers that refuse leases get a
  permanent mapping as before. Where UPnP is switched off it says so and says what to do instead;
  the relay still works for devices on your own network either way. The
  port-forwarding code had been in the project since the JavaScript port,
  reachable only from a command-line verb.


- **Change where a game's save folder is, from its Manage tab.** The folder was
  fixed once a game was tracked, and could only be moved from the command line.
  It now has a Browse button beside the App ID, refuses the folders tracking has
  always refused, and asks before moving. Files sync by their position *inside*
  that folder, so two devices can point at completely different paths and still
  hold the same save — which is what makes this useful for games that keep saves
  in a folder named after your Steam or Epic account, where the name is
  different on every machine.

- **"Ask me where to keep it" for games another device syncs.** OpenSave works
  out a folder from where the game lives on the other device, which is why it
  usually needs no setup, and that stays the default. Where the guess is least
  reliable — a second drive, a folder you moved, a per-account save directory —
  Settings can now ask instead. Games waiting for a folder appear at the top of
  the Games page with the path they use on the other device, and nothing syncs
  until you choose. The other device is told plainly that yours is waiting,
  rather than being shown the same "not tracked" state as a game you removed on
  purpose.

- **Cover art on a relay you run yourself.** The relay has been able to look
  up artwork for games Steam has no cover for since the key handling landed,
  but there was no way to install the key alongside the Google secret and
  nothing said where to get one. `install-relay.sh` now takes
  `--steamgriddb-key-file`, handled exactly as the Google secret is — read
  once, copied to a root-only file, never printed, and no value-on-the-command-line
  variant, because an argument is visible in `ps` to every user on the machine.
  Both secrets now share one env file rather than the second overwriting the
  first. `docs/RELAY.md` says where to get a key, why each relay needs its own
  rather than sharing, and how to check it arrived.

### Security

- **Web pages can no longer drive the app.** The app's local API answered
  every request from this computer with a blanket "any website may call me",
  and the default port is a well-known number. A page on any site you had
  open could read your settings — node ID, room code, relay address —
  untrack games, restore an old snapshot over a current save, or point your
  relay setting at a server of its choosing, all from JavaScript, all without
  you noticing. Only the app's own window is allowed now; a request from any
  other page is refused outright rather than merely denied a reply, because
  a plain POST has already happened by the time a browser decides whether to
  show the answer. The command line and the Steam Deck plugin are not
  browsers and are unaffected.

- **Nobody else in your relay room can unpair your devices or untrack your
  games.** The three messages that carry those actions were sent with no
  proof of who sent them, and the relay hands every message to every device
  in the room while also announcing each device's paired IDs. Anyone holding
  the room code could have switched your sync off in a paired device's name.
  Those messages are now signed like everything else and act only on the
  device that provably sent them — never on a name written inside the
  message. On a local network the same omission had the opposite effect: a
  device that had authenticated before correctly refused the unsigned
  message, so an untrack never registered there. Fixed together.

- **Your private key and Google tokens are no longer readable by other
  accounts on a shared Linux or Mac.** The folder holding the database was
  created open to everyone on the machine, and the database inside it with
  the system default. It is now private to your account, and an existing
  install is tightened the next time OpenSave starts. Windows was never
  exposed; its profile folder carries its own protection.

- A replayed request could slip past the nonce check if the sender's clock
  ran ahead: the nonce was forgotten before the timestamp went stale. Nonces
  are now remembered for twice the allowed clock skew.

- **Updates are checked against the checksums published with them.** The only
  thing between a downloaded update and a rename over the running program was
  a size check and the first two bytes of the file — anything beginning "MZ"
  passed. The connection to GitHub is encrypted, which protects the transfer
  and says nothing about the file: an altered release asset would have been
  installed and run without a murmur. Both the app and the command line now
  verify a download against the release's `SHA256SUMS`, as the relay installer
  already did, and refuse to install anything that does not match — including
  when no checksums are published at all, because "we could not check, so we
  installed it" is not a defence.

  This is not the same as signed updates. Checksums fetched from the same
  release as the file are only as trustworthy as that release. It closes the
  likelier gap — a file altered in transit or at rest — and signing with a key
  that never touches CI is the step after it.

- **Devices on your network are identified by proof, not by address.** A peer
  was recognised by the network address it connected from, which anyone on the
  same network can take — by ARP spoofing, or simply by being handed that
  address after the real device's DHCP lease expired. Requests between paired
  devices now carry proof that the sender holds the key pinned when the two
  paired, covering the route, the method and the contents, and each one is
  single-use so a captured request cannot be replayed or re-aimed.

  As with relay sync, both devices need this version: until then a pair keeps
  working on the old check, and protection latches on the first request that
  proves itself. A pairing with no key behind it has nothing to prove with —
  unpair and pair those two again to give it one.

- **Internet sync is now end-to-end encrypted and authenticated.** Saves sent
  through a relay are sealed between your two devices, so the relay passes on
  data it cannot read — not even ours — and each request now carries proof that
  it came from the device it says it did.

  Before this, the connection to the relay was encrypted but the contents were
  not, so anyone you had given your room code to was in a position to read what
  passed through. It was never reachable from the open internet: a room code is
  twelve characters from a cryptographic generator and is not guessable, so in
  practice this meant the people you had deliberately shared a room with.

  A relay can still see that two devices are talking, roughly how much data is
  moving, and which games by id.

  **Two things worth knowing.** Both devices need this version before either
  protection applies; until then a pair keeps working exactly as before, so an
  upgrade part-way through never looks like a device that stopped talking.

  And **pair your devices again over the internet once both are updated.**
  Encryption needs a key that the two devices exchange while pairing, and
  pairing over a relay never stored one — it was sent and quietly discarded, on
  every version up to this one, so no existing internet pairing has a key to
  encrypt with. Nothing is lost by leaving it: those pairs keep syncing exactly
  as they always have. Re-pairing is simply how you turn the new protection on.
  Pairings made over a local network are unaffected and always kept their key.

  LAN sync is unchanged: it never involves a relay, but it is not encrypted and
  identifies a device by its network address, so treat an untrusted network
  accordingly.

### Fixed

- **Re-tracking a game puts it back where it was on every device.** Untracking
  a game on one device removes it on the others, and tracking it again brought
  it back — by guessing each device's folder from the re-tracking device's
  path. For a device that had never had the game that is the right thing to
  do; for one that had, it was wrong: the folder it was actually syncing, saves
  and all, was left behind for a new empty one at the guessed path, and the
  real saves stopped syncing without a word. Each device now remembers where
  it kept the game and restores it there, as long as that folder still exists.

  Untracking also now forgets everything the game had agreed with its peers.
  Game IDs come from the name, so a game tracked again has the same ID, and
  the old record of "both devices held this file" came back with it. If the
  folder had lost a file in the meantime, the first sync read that as a
  deletion to pass on and removed the peer's copy. A game tracked afresh now
  starts with no history, and a file the peer has that this device lacks is
  simply pulled.

- **Placing an offered game no longer leaves its own offer behind.** When
  you chose a folder for a game another device offered, the offer could
  reappear a moment later: the other device asks about the game every few
  seconds, and if one of those requests was already being answered while you
  placed it, its "this device has no folder for that" conclusion was written
  down after your placement had made it false. The check and the write are
  now one step, so an offer can never be recorded for a game that is tracked.

- **A save deleted right after it synced no longer comes back.** OpenSave
  keeps a record of which files both devices have held, and "in that record
  but missing on one side" is how it knows the missing side deleted a file
  rather than never having had it. That record was rebuilt after every
  transfer from a fresh look at the folder — and a file deleted in the moment
  after it arrived was already gone from the folder by then, so the rebuild
  erased the one entry that proved it had been shared. The next sync saw the
  other device's copy as something new and pulled it back, undoing the
  deletion with no sign anything had happened. On Linux this hit five times in
  six.

  An entry now stays in the record until the deletion has reached both sides.
  And for the case where a device deletes a file and the other device creates
  a new one under the same name before that propagates, the newer file wins
  rather than being deleted: the record of what was removed says so, and it is
  now trusted over the older evidence.

- **Typing a Steam App ID now tells you whether it's right.** As you enter
  one, the field checks with Steam and shows the store title it belongs to —
  or says that no game has that number, or that Steam couldn't be reached from
  this network. Before, the only feedback was whether a cover eventually
  appeared, and a cover that doesn't appear looks the same whether the number
  was mistyped, the game has no art, or the network blocks Steam's CDN. That
  is how "I added the App ID but nothing happens — am I doing something
  wrong?" gets asked, with no way to answer it from the app.

  Changing an App ID also clears the app's memory that art for that ID was
  missing. A cover that failed to load once was remembered as absent for six
  hours, so correcting a number a minute later — or the network coming back —
  changed nothing until then. Reported by mufaaf.

- **A save rewritten twice within one clock tick no longer keeps its old
  hash.** File size and modification time identify a file's contents only if a
  second write can't leave both unchanged, and within a filesystem's timestamp
  granularity it can — a fixed-size save written twice in quick succession
  would have the first write's hash handed back for the second, and the sync
  would see nothing to do for a save that had changed. A file is now only
  remembered once it has been still for a couple of seconds, the same rule git
  applies. Caught on Linux, where the kernel's coarser file times made it
  reproducible; it had passed on Windows by luck of the clock.

- **"Start when the computer starts" now starts in the tray, as it always said
  it would.** The setting's own description promised a launch minimised to the
  system tray, and it did not: the entry it registered launched OpenSave
  exactly as a double-click does, so every boot brought the full window up over
  whatever you sat down to do. It now launches hidden, with the tray icon as
  the way back in. Entries registered by earlier versions are repaired the
  next time OpenSave runs, so there is nothing to re-tick.

  If no tray is available — some Linux desktops have none without an
  extension — the window is shown after all rather than left unreachable.
  Reported by mufaaf.

- **A watch that lost track of a folder now finds its way back.** Watching a
  folder tells you what happens next, and everything the watcher did to correct
  itself was driven by another change arriving. When the change was the thing
  that went missing — a burst big enough to drop events, a new subfolder that
  ended up watched by nobody — the watcher was left holding a picture of the
  folder that was wrong, and nothing was ever going to correct it. It stayed
  wrong for as long as the folder stayed quiet.

  That picture is what decides whether a save has changes worth protecting
  before another device's copy is applied, so a wrong one is wrong in the
  direction that loses a save. Every watched game is now re-checked on a timer
  and put right if it has drifted, so this lasts minutes at worst instead of
  indefinitely. A game nothing has touched still produces nothing.

- **OpenSave no longer stops a game from deleting its own save (Windows).**
  While a save was being read — to hash it, to send it, or to archive it into a
  snapshot — Windows would not let anything else delete that file, and OpenSave
  reads every tracked save on a timer. A game deleting a save slot at the wrong
  moment got an error from an operation that normally cannot fail. Saves are
  now opened in a way that permits it.

  One related case is beyond our reach: Windows refuses to let any program
  replace a file that is open, whatever we ask for, and some games save by
  writing a new file and renaming it over the old one. The defence there is
  reading less — the caching added this release means unchanged saves are not
  opened at all, which is now the main reason it exists.

- **A game whose watcher failed to start was never watched again.** Starting a
  watch happened once — when a game was tracked, or when the daemon started —
  and a failure was only written to the log. A save folder on a drive that
  mounts a few seconds after login, a folder briefly held by another program,
  a passing permission error: any of those left that game watched by nobody
  for the rest of the session, with no auto-snapshots and no syncing on
  change. Nothing said so, because a watch that does not exist raises no
  events to reveal its absence. The watch set is now reconciled every minute,
  which starts anything missing and leaves existing watches alone.

  The same shape, one level down: a new subfolder is put under watch when its
  creation event arrives, and if that registration failed the folder stayed
  invisible. Failures are now remembered and retried on the next pass.

- **Memory with a large library.** Watching a save folder costs 64 KB per
  folder, and OpenSave watches every subfolder of every game it tracks, so a
  library of a few hundred games was holding hundreds of megabytes in event
  buffers before a single save had been read. That buffer is now 8 KB, which
  is still around a hundred events in flight for one folder — save folders are
  not high-event places.

  Two things made that safe to do. Dropped events used to be discarded in
  silence: every watcher error was ignored, including the one that means
  "events were lost", so a missed change stayed missed. An overflow now
  triggers a rescan, which finds whatever the lost events would have said.
  And the hash cache, which was a fixed 64 MB sized for an ordinary library,
  now scales with how many games are tracked — too small a cache evicts
  entries it is about to want and quietly goes back to re-reading saves.

  Reported by someone tracking 350+ games across three machines, whose drive
  was audibly busy at idle.

- **"Sync stalled" warnings appeared at random.** Two identical sweeps ran on
  the same thirty-second interval looking for stuck syncs, and only one of
  them raised the warning — so whichever fired first decided whether you were
  told. The duplicate is gone.

- **Configuring a self-hosted relay's secrets could silently do nothing.**
  `install-relay.sh` runs the relay as its own `opensave-relay` account, but
  `opensave-relay setup` is run with `sudo` and wrote the secrets file owned by
  root and readable only by its owner — so the service could not read it. The
  key was stored, `opensave-relay config` reported it as configured, and the
  relay went on answering "no key configured". There was nothing to pull on.

  Setup now hands the file to the account the service runs as, reading that
  account from the unit rather than assuming it, and says plainly when it
  cannot. `config` warns whenever the file's owner and the service account
  disagree.

  Separately, re-running the installer to add one secret used to erase the
  other — adding a SteamGridDB key to a relay that already did Google Drive
  sign-in silently removed the sign-in. It now replaces only the values passed
  on that run.

- **A relay could exhaust its SteamGridDB key and keep asking anyway, and its
  artwork cache never stopped growing.** Both matter for the same reason: one
  key serves everybody using that relay.

  A rate-limited key produced no backoff at all — every client's every miss
  became another request against a service already refusing them, which is how
  a brief limit becomes a long one. A relay now stops asking when SteamGridDB
  replies 429 or 503, honouring `Retry-After` where one is sent and capping it
  at fifteen minutes so a stray header cannot disable artwork for a day. A
  paused lookup is never recorded as "this game has no art", which would have
  blanked a cover for hours because of a momentary limit.

  The cache ignored expired entries on read but never removed them, so every
  distinct game name anyone ever scanned stayed resident for the life of the
  process — against a service unit that caps the relay at 512 MB. It is now
  bounded, dropping expired entries first and only then the oldest live ones.

  `/health` reports both, as `steamGridCached` and `steamGridPausedFor`, since
  neither failure is visible from the outside otherwise.

- **A scan location you added yourself was barely looked at.** Adding a folder
  under Settings and running a scan checked neither the folder itself nor
  anything below its immediate children, so the usual outcomes were "it found
  nothing" or "it offered my whole game install".

  Three causes, all in the one branch that handles user-added locations:
  the folder you added was never a candidate itself, only its children — so
  pointing straight at the folder your saves are in found nothing at all;
  children were listed exactly one level deep; and the result was never
  narrowed to where the saves actually are, which every other part of the
  scanner does. A games library therefore proposed whole installs.

  Measured against a real Steam library on a second drive: adding the library
  folder offered 17 game installs, two of them over 100 GB, and neither of the
  two real save folders inside them. It now finds
  `Batman Arkham Knight\BmGame\SaveData` and `GarrysMod\garrysmod\saves`,
  and pointing directly at either of those folders now works too.

  A folder holding other folders is still not offered as a save itself, so
  adding a games directory does not propose syncing the directory; and where
  nothing inside looks like a save folder, the game folder is still offered as
  before — a container you can correct beats nothing. The search below each
  child reuses the existing bounded walk, so it cannot turn a scan into a
  full-disk crawl.

- **Cloud backups made on one device could not be restored on the other.** A
  game's id is the slug of its display name, and a backup is stored as
  `<id>__<branch>__<snapshot>.zip`. Track the same title by auto-scan on one
  device and with **Track folder** on the other and the two names differ, so
  the ids differ, so the provider ends up holding two differently named sets of
  files — one of them shown under a bare slug, because the other device's id
  matches nothing locally. Each device would only restore its own.

  Linking the two under **Manage → Linked Copies** looked like the answer and
  did nothing, which is what made this baffling rather than merely awkward:
  links were resolved on the peer-to-peer sync path and nowhere in the cloud
  screens. They are now resolved there too. A linked game lists and restores
  the other device's backups, and the browse screen shows one game instead of
  two.

  Only ids you have actually linked are accepted — an unlinked backup is still
  refused. Removing a game's cloud copies on untrack was deliberately left
  alone: a linked id is another device's name for a title it is probably still
  tracking, and deleting its backups because this device stopped following the
  game would be silent data loss somewhere nobody was looking.

- **Constant disk activity and high memory while completely idle.** With a
  paired device online, OpenSave re-read and re-hashed *every byte of every
  save file* roughly every twenty seconds, whether or not anything had
  changed — once to answer the other device's ping, again for the sixty-second
  reconcile, and again for every manifest the peer asked for. None of it was
  visible, because the reading happens *before* the comparison that finds
  nothing to do: the app truthfully reported "no syncs running" while keeping
  a hard drive busy indefinitely. Reported as a machine slowing down for
  everything else, with the drive audibly working and hundreds of megabytes
  resident, all of it clearing the moment OpenSave was killed.

  The memory was not a leak. Each pass built a fresh block list for every file
  and dropped it moments later, and that churn keeps Go's heap target high
  while the runtime returns pages to the system lazily.

  File hashes are now remembered and reused while a file's size and
  modification time are both unchanged, so an idle folder costs a directory
  listing instead of a full read. Turning off auto-sync did not avoid any of
  this, incidentally — the ping path hashed every tracked game regardless — so
  quitting the app was the only workaround.

  Reusing a hash is only safe if nothing can change a file without the app
  noticing, so: anything OpenSave itself writes into a save folder drops that
  folder's cached hashes outright rather than reasoning about which files it
  touched; a filesystem event does the same; and every entry is re-read from
  scratch after an hour regardless, which is what catches a program that
  rewrites a file while preserving its size and timestamp. That last case is
  the one a size-and-time check cannot see, and it is why the periodic re-read
  exists rather than being optimised away.

- **A deleted save could come back, even hours later.** Deleting a save was
  never written down — it was worked out afterwards by subtraction, from a
  record of which files both devices were known to share. That record is
  rebuilt from what the two devices currently hold, so rebuilding it after a
  deletion removed the very evidence the deletion depended on. The file then
  looked like something the other device had and this one lacked, and it was
  copied back onto the machine it had just been deleted from.

  Deletions are now recorded when they happen, along with what the file
  contained at the time. A recorded deletion is only ever applied to another
  device whose copy is byte-for-byte what was deleted — if that device changed
  the file in the meantime, its version is newer and is kept instead. So a
  deletion can propagate reliably without ever being able to remove work
  somebody else did afterwards.

  There was a second way the same thing happened: a sync decides what to do and
  then does it, so deleting a save while one was already running meant the sync
  faithfully restored the file it had been told to copy. A transfer no longer
  writes back a file that was deleted here while it was running.

  Not claimed as closed. Deleting a save in the same instant it finishes
  arriving on the other device still loses the deletion roughly one time in
  twenty-five, measured over 135 attempts. The file comes back rather than
  anything being lost, and every other timing tested propagates correctly, but
  the race is narrower now rather than gone.

- **A save deleted just after syncing could come back.** A file only counts as
  deleted once both devices have recorded holding it, and that record was
  written after a round trip to the other device. Deleting inside that window
  read as "the other device has a new file" and pulled it back. The device that
  received the files now reports which ones, so the record is written
  immediately. Measured while the machine was busy: four deletions in twenty
  were lost before, none after.

- **OpenSave could refuse to close.** Stopping a save folder's watcher waited
  for it without limit, and if a game created a subfolder at that moment the
  wait never ended — the window stayed open and the process had to be killed.
  Captured from a real hang, not theorised.

- **A junction or symlink could be used to track a folder that is off limits.**
  Pointing a game at your home or Documents folder was refused; pointing it at a
  link to the same folder was not. That matters most for restoring, which
  empties its target first. The same hole let one folder be tracked as two
  separate games, giving it two watchers and duplicate snapshots.

- **One badly-named file no longer stops a whole game syncing.** Names that are
  ordinary on Linux and macOS — a `?`, a `*`, a trailing dot — cannot exist on
  Windows, and the first one encountered aborted the entire transfer, so nothing
  else arrived either. Those files are now skipped and reported by name. A colon
  was worse than an error: Windows accepted the write and put the contents
  somewhere the folder never shows.

- **macOS devices now agree with Windows and Linux about accented filenames.**
  macOS stores `café.sav` as `e` plus an accent mark; everyone else stores it as
  a single character. Neither system treats the two as the same file, so a save
  synced from a Mac never matched the copy already there and the devices could
  not converge.

## [2.3.1] — 2026-08-22

Three things reported within a day of 2.3.0, and none of them lost anything —
which is why they were hard to spot from the outside. A save that was applied
correctly, a rule that was in force, a sign-in that was configured properly:
in each case the work happened and the screen said otherwise.

### Fixed

- **Files that shouldn't sync stay on screen after you save them.** Setting
  exclusions on a game, saving, then reopening Configuration showed an empty
  box. The rules were never lost: they were stored, and every sync applied
  them. Only the reply the screen reloads from left the field out, so it read
  as blank while working exactly as set. The natural response is to type them
  again, and each re-save wrote the same correct value while still looking
  like it had failed. Reported on SteamOS.

- **Your own Google OAuth app works with only a client ID entered.** Supplying
  your own credentials is what we recommend to anyone hitting Google's
  verification limits, and it failed in the configuration people were most
  likely to try. Entering a client ID without a secret sent that ID to our
  relay to be paired with *our* secret — the only one it has — and Google
  refused the mismatch. The failure surfaced as a token error naming nothing
  you could act on. Your own client now always goes straight to the provider,
  and a Google client ID saved without its secret says so, and where to find
  it.

- **A sync no longer fails to repair a merge-base it could have repaired.**
  After pushing, this device records what the peer was handed so a later sync
  can prove the push landed. It was recording its own save as it stood at the
  end of the sync instead — for a game that writes while it runs, a state the
  peer was never offered and could never be seen holding. Nothing broke
  visibly; a recovery simply never ran, and a merge-base stranded by a lost
  confirmation stayed stranded.

- **Upgrading a self-hosted relay actually replaces the running one.** The
  installer starts the service if it is stopped, which does nothing to one
  already running — so an upgrade wrote the new binary, reported success, and
  left the old one serving. It now restarts a running relay, and reports the
  version being served rather than the one just written to disk.

### Added

- **The app says what a release is about, not just what changed in it.** The
  What's New screen listed the bullets and dropped the summary above them, for
  every release. That summary is the part that explains what the rest is for.

## [2.3.0] — 2026-08-21

Mostly about saves that were never in one folder to begin with. A game whose
save is split across several places — a save folder here, settings under
Documents, a profile in AppData — is one game again, and every location travels
with it through sync, snapshots, restore, backups and conflicts. Alongside it,
files that should never sync can be excluded per game, written like a
`.gitignore`.

The auto-scan was rebuilt around the same problem: it now says what is in each
folder before you commit to it, hides the empty ones, and shows one tile per
game instead of one per folder. Self-hosting a relay is a single command. And
there is a guide for somebody who has never opened the app.

The other half of the release came out of going looking for what was quietly
wrong rather than waiting to be told. A save is now copied before anything
overwrites it, instead of the risk being estimated from a record that several
parts of the app were expected to keep current and none of them did. Room codes
were short enough to enumerate. A relay address that would have put save files
on the wire readable was accepted without comment. The check meant to stop two
save locations owning the same file did nothing at all on Linux. And what the
documentation said a relay could see was not what a relay can see.

### Thanks

- **u/enigmacarpc** — tested this release through its betas, and stayed with
  each problem until it was actually understood rather than merely closed.

### Security / safety

- **A save is snapshotted before anything overwrites it.** Applying a peer's
  changes could replace or delete local files with no copy kept, guarded only
  by a heuristic: before pulling, the engine asked whether the save held
  anything no snapshot had captured, and refused to sync if so.

  That question was too broad and its answer unreliable. Too broad because it
  asked whether *anything* was arriving rather than whether anything was
  *leaving* — a pull carrying only files this device had never held can destroy
  nothing, yet was refused because some unrelated folder had been edited. That
  is a config folder holding a save folder hostage, which per-location lineage
  exists to prevent. Unreliable because the record it consulted was only ever
  written by the watcher's automatic snapshot: a snapshot taken by hand did not
  update it, and neither did a sync, so it was as likely to be stale as
  accurate.

  Now the files a sync would actually destroy are identified — those a pull
  writes over, and those a peer's deletion removes — and a snapshot is taken
  before it proceeds. Deletions are included deliberately: they take the local
  copy just as thoroughly as an overwrite, and are easier to be wrong about,
  the file being gone rather than replaced with something recognisable.

  If that snapshot cannot be taken, **the sync stops** rather than guessing. A
  full disk or a missing backups folder is visible and fixable; a save
  overwritten with no copy behind it is neither.

- **Room codes are ~60 bits instead of ~19.** Two words from a list of eight
  plus four digits is 576,000 possibilities — small enough to enumerate the
  entire keyspace rather than guess at it — and they came from `Math.random()`,
  which is not a cryptographic generator. Anyone holding a room code learns
  each device's name, its type, and the games it tracks, and can send pairing
  requests; the guide already said to treat one like a password, and now that
  is true. Twelve characters from a 32-symbol alphabet, from the platform's
  secure generator, with the shapes people mistype left out. Existing codes
  keep working.

- **A relay that would carry saves in the clear is refused.** Nothing in
  OpenSave encrypts the sync payload, so `wss://` is the only thing between a
  save file and the network it crosses — which makes "ws or wss" a security
  decision rather than a preference, and nothing checked it. Refused now at the
  settings screen, at `config set relay-url`, and at the connection itself,
  that last one because `OPENSAVE_RELAY_URL` passes through neither of the
  others. Still allowed where the network is the trust boundary: a LAN, a
  private overlay such as Tailscale, or this machine.

- **What the relay can see is described accurately.** The guide said a relay
  "cannot read your saves". It can: there is no end-to-end encryption, the
  encryption ends *at* the relay, and the process handles save data in the
  clear. It stores none of it, which is the part that was true. Corrected
  wherever it appeared, alongside the honest consequence — whoever runs a relay
  is being trusted with what passes through it, which is the real argument for
  running your own.

- **One missed ping no longer means a device has gone.** A single failed probe
  marked a paired device offline, and a probe is a three-second round trip — so
  a busy machine, a brief wifi drop, or a laptop that suspended for a moment
  was enough. The device showed as offline while sitting on the same desk, and
  a sync started in that window failed with "no online peers available". Three
  consecutive failures now; a single reply restores it immediately.

- **Overlapping save locations are refused on every platform.** The check that
  stops two locations owning the same file compared paths using the host's own
  conventions, so a Windows-style path was only understood on Windows. On Linux
  it recognised no overlap at all and let every one through — and overlapping
  locations fight: the same file lands in two manifests, each sync patches it
  twice, and a deletion propagated for one is pushed back by the other.

### Changed

- **The public relay is `relay.opensave.org`, on hardware the project rents.**
  Internet sync went down twice in a fortnight. Both relays were free tiers,
  and both were switched off for exhausting an allowance: a relay holds
  connections open and never idles, so it spends a month's quota simply by
  existing. That was never a hosting accident to be waited out — it is what
  that arrangement does to this kind of service, and a third free tier would
  have ended the same way.

  The address now belongs to the project rather than to a host. Moving
  machines from here is a DNS change nobody has to notice, which is the point:
  each of the last two moves cost an emergency release and a banner asking
  every user to retype a setting by hand.

  **A relay address you set yourself is left exactly as it was.** Only installs
  still holding one of the three abandoned addresses are moved — including the
  one that was never a shipped default, but went out in a website banner during
  the second outage. Anyone who followed that banner is carried over too, since
  otherwise the people who did what we asked would have been the only ones left
  behind.

  Google Drive sign-in moves with it: the relay proxies that step, which is why
  sign-in failed during both outages alongside pairing.

### Fixed

- **The relay installer no longer hands out an address the app refuses.** It
  printed the machine's public address with a `ws://` scheme and told you to
  paste it in — which the client now declines, so a correctly installed relay
  looked broken. It offers an unencrypted address only where the network is the
  trust boundary, and on a hosted server prints none at all, saying why.

- **The daemon's port can be changed and stay changed, and a clash says what
  to do.** `daemon start --port` only ever applied to one run, the field in
  the window is no use on a headless box, and there was no `config set` key —
  so a machine where 8383 was already taken had no durable way off it. There
  is now `opensave config set port <n>`.

  `--port auto` also does what it looks like. `--port 0` used to be
  indistinguishable from not passing the flag at all, because 0 was the
  internal "not given" sentinel, so asking for any free port silently started
  on the configured one instead. And a clash printed the raw bind error and
  nothing else; it now says a second OpenSave is the usual cause and lists the
  three ways out.

- **`opensave-relay` no longer ignores its arguments.** It accepted anything
  you typed, discarded it, and started a server. Somebody self-hosting ran
  `opensave-relay config set relay-url wss://...` — reasonable, since that is
  roughly what the client command looks like — and got `bind: address already
  in use`, because the arguments went nowhere and the only thing left to do
  was start a second relay beside the one already running. The error described
  neither what they asked for nor what was wrong with it. It now recognises
  that shape, says `relay-url` is a client setting and where it belongs, and
  exits non-zero. `--help` and `--version` work too, and a port clash on
  startup now says what a port clash usually means.
- **OneDrive's setup is where you hit the problem, not three screens away.**
  It ships with no OAuth credentials — Microsoft does not allow a shared
  public app — so it needs your own before it will connect at all. A client-ID
  box did exist, under Settings → Sync, in a row of three unlabelled inputs;
  but the failure told you to look under Settings → Cloud Backup, which is a
  different tab, and nothing said what to create or where. Selecting OneDrive
  now opens the field in place, with a link to the Azure portal and the
  redirect URI to register.
- **Your own OAuth app, set beside the provider it belongs to.** The client-ID
  inputs have moved out of Settings → Sync and into Cloud Backup, under **Use
  your own OAuth app**, next to the provider you are connecting. They also now
  take the client SECRET, which the daemon has always read and nothing could
  set; and changing an id while you are signed in now signs you out, because
  the tokens were issued to the previous app and no refresh of them would be
  accepted — leaving them in place showed "Connected" over credentials that
  could not work.

  For Google Drive this is the real fix for the weekly re-login: the built-in
  credentials belong to a shared app still in testing, and consent expires on
  a timer. Your own client id does not.
- **`opensave scan --json` no longer ignores the flag.** It printed the
  formatted listing and exited 0, which is the worst way to not support
  something: a script piping it to `jq` got a parse error rather than an
  unknown-flag message, and the manual said every command accepts `--json`.
  It now emits the results in the same order the printed listing numbers them,
  so index *n* is what `add n` tracks, with the file count, size, last-written
  time and grouping each row carries.
- **Exclusions now cover a game's extra save locations, not just its main
  folder.** A rule protected the save folder and was quietly ignored
  everywhere else — so a device-specific config kept in a game's settings
  folder, which is one of the commonest reasons to have a second location at
  all, travelled to the other machine anyway. Worse than travelling: with the
  rule on one device only, that device pushed its own copy over the other's,
  destroying the very file the rule was written to protect.

  It was invisible from outside, because nothing reports a file that synced.
  The signal was internal — the guard hash has always been computed with every
  location filtered, so it left the file out while the sync carried it across.
  The two halves disagreed about whether the file existed.

  Every location now applies the rules exactly as the main folder does:
  filtered on both sides before anything is compared, filtered out of the
  lineage so a missing file is never read as a deletion to propagate, and with
  the merge base translated so adding a rule does not raise a one-off conflict.

### Added

- **The relay installer can be given a Google client secret.** A relay
  completes Google Drive's sign-in for clients using the built-in credentials,
  and the installer had no way to supply what that needs — so an installed
  relay synced correctly and failed sign-in, fixable only by knowing the
  variable's name and hand-writing a systemd override. `--google-secret-file`
  takes a path rather than the value, since an argument is visible to every
  user on the machine while the command runs, and the file is stored root-only
  and removed by `--uninstall`. Not needed for sync, and not needed at all by
  anyone using their own OAuth credentials in the app — that path talks to the
  provider directly and never reaches the relay.

- **Snapshots record what they hold, file by file.** Each one now notes the
  hash of every file it captured, written once and never revised, so "is this
  exact save recoverable?" can be answered exactly instead of inferred from a
  single whole-save value that nothing kept current. Snapshots taken before
  this have no such record and are treated as unproven, which is the cautious
  side.

- **The frontend has tests now.** It had none — not a thin suite, none — while
  the Go side had forty passing packages. That gap was not academic: of the
  frontend bugs found in this cycle, three were pure decisions sitting inside
  `.svelte` files, where the only way to exercise them was to open the app and
  look. Which folder of a game counts as the save. Whether a folder already
  tracked as its own game may be adopted as a location of another. Whether a
  truncated count reads as a floor.

  Those decisions now live in `src/lib/scan.js` and `src/lib/ignorerules.js`,
  with 31 Vitest cases against them, each one a mistake that actually reached a
  build rather than a hypothetical. They run in 8ms and are wired into CI as
  their own job, so they do not queue behind a thirty-minute race run.

  Deliberately NOT moved: anything that needs the daemon. Whether a file is
  excluded is answered by the daemon, which holds the matcher the sync engine
  itself uses — a second, nearly-right copy in the client would be wrong in the
  worst direction, telling someone a file is protected when it is not.

- **A one-command relay installer.** Self-hosting meant fetching a binary,
  writing a systemd unit, opening a port, and — for the encryption clients
  default to — a reverse proxy with the two WebSocket settings everyone
  misses. All of it identical on every machine, which makes it a script's job.
  `packaging/relay/install-relay.sh` does the lot, takes `--domain` to get a
  certificate automatically via Caddy, prints the relay URL and the exact
  client commands when it finishes, and `--uninstall` reverses it.

  It runs as root, so two things are not optional: the download is verified
  against the release's `SHA256SUMS` before anything is installed, and
  `--dry-run` prints every change it would make — the systemd unit included —
  without privileges and without touching the machine. It cannot point DNS at
  your server; that is the one step only your registrar can do, and without it
  the relay serves plain `ws://` and says so.

  Now tested on real Linux rather than only in dry run, which immediately
  found that it hung forever. It ran the freshly installed binary to report
  its version — and every relay before this release ignores its arguments and
  starts a server instead, so that call never returned. The unit file went
  unwritten and a stray relay was left listening. Installing v2.2.1, the
  version anyone running the script today would get, reproduced it exactly.
  It now reports the tag it installed, which it already knows, and does not
  execute a binary downloaded seconds earlier just to ask it a question.

  Verified end to end afterwards on Ubuntu with systemd: install completes in
  about a minute, the service is active and enabled and runs as its own
  unprivileged user, it survives a restart, two clients on that machine find
  each other through it and a save edited on one arrived on the other in about
  three seconds, and `--uninstall` leaves no service, unit, binary or user
  behind.

- **`OPENSAVE_RELAY_URL` pins the relay from the environment.** Settings live
  in SQLite, which is awkward for a machine that is provisioned rather than
  configured — a container, or an image rebuilt onto a fresh volume, where
  running a command once after first boot is not a step you get to take.
  While the variable is set it overrides the stored value on every read, so
  the window, the CLI and the sync engine all agree on which relay is in use;
  the field shows it and says where it came from, and `config set relay-url`
  refuses rather than pretending to save. Your stored setting is untouched, so
  unsetting the variable returns to it. Prefixed deliberately — a bare
  `RELAY_URL` is a name other things use, and silently redirecting someone's
  sync traffic over a collision is not worth eight characters.
- **Files that shouldn't sync can be picked from a list instead of typed.**
  The pattern box asked you to name a file you had to already know, in a
  folder you could not see, in a syntax you had to learn — and said nothing
  until the file turned up on another machine days later. **Pick from your
  save folder** now lists what is actually there, across every save location,
  each file marked *syncs* or *won't sync*.

  Ticking a file writes the pattern, anchored so it can only ever mean that
  one file. Unticking one caught by a wildcard adds an `!` exception rather
  than discarding the wildcard. The verdicts are computed by the same matcher
  the sync engine uses, on the same relative paths, and they update as you
  type — so a rule can be checked before it is trusted, rather than after.
  Patterns still matter for files that do not exist yet, like `*.log`; this
  is a way in, not a replacement.
- **A CLI guide and a relay guide.** The command reference has always listed
  what exists; neither said where a command belongs. Somebody self-hosting a
  relay had the container running and asked for the command to join the room
  from the CLI *on the relay* — a question with no answer, because the relay
  is a passive broker and joining is something gaming devices do. Both guides
  now lead with that: [`docs/CLI.md`](docs/CLI.md) opens on which machine runs
  what and which commands need a daemon, then gives worked sequences for
  pairing, internet sync, headless setup, snapshots, split saves, exclusions
  and scripting; [`docs/RELAY.md`](docs/RELAY.md) covers self-hosting, TLS,
  and the reverse-proxy settings WebSockets need.
- **A Getting Started guide**, for people who have not used OpenSave before:
  the whole thing from a fresh install, explaining each term as it arrives,
  including how to read a scan result, what to do when two devices disagree,
  and a glossary. [`GETTING_STARTED.md`](GETTING_STARTED.md). The User Guide
  stays as the reference.
- **Auto-scan says what is actually in each folder, and hides the ones holding
  nothing.** Every result now shows its file count, its size, and when it was
  last written. The last of those is the one that earns its place: the same
  game is routinely detected in three or four places at once — the Steam
  folder, wherever the launcher wrote it, and one left behind by an install
  that has moved on — and until now there was nothing on screen to say which
  was the live save. On the library this was built against, 24 of the 30 games
  found in more than one place had over two months between the freshest folder
  and the stalest.

  Folders holding no files are hidden by default, because Steam creates one
  for every game you own whether or not saves go there. That was 48 of 235
  results — a fifth of the list, all of it rows nobody could use. **Show N
  empty** in the scan toolbar brings them back, for tracking a game before it
  has saved for the first time, and `opensave scan --all` is the same thing.

  A folder that could not be read is reported as unknown, never as empty, and
  is never hidden. Measuring can fail — an unreadable subfolder, a path the
  walk chokes on — and a folder we failed to look inside is exactly the one
  that must stay on the list.
- **Auto-scan shows one tile per game, not one per folder.** A game found in
  several places used to produce several rows, scattered through the list
  rather than adjacent, because each came from a different detection pass.
  They are one tile now, with **found in N folders** underneath; opening it
  labels each folder with what it is.

  The labels matter more than the collapsing, because the duplicates are not
  one thing. A folder **inside** another is the same files seen twice, and
  cannot be tracked separately at all — two locations over one set of files
  fight over them. A folder **beside** the save folder is another piece of the
  same save, and those are now offered together as one game with extra
  locations: TrackMania's Scores, Tracks and Profiles go in with one click.
  A folder somewhere unrelated is **another copy**, usually left by an install
  you have moved on from, and is offered but never assumed.

  Two folders are only treated as one game when they share a Steam AppID, or a
  name specific enough to mean something. Rows called "Saves" or "User Data"
  are left alone: grouping on a name that could belong to anything would merge
  unrelated titles, which is the one mistake here that ends with a save in a
  folder nobody chose. When the grouping does miss a pair, ticking both and
  choosing **Track as one game** overrides it.
- **Files that shouldn't sync can be excluded per game.** Some games keep
  device-specific settings in the same folder as the save — Neva keeps
  `Config.gs` beside `Progress.gs` — and copying those to another machine can
  break the game there. The folder cannot be narrowed without losing the save,
  so the exclusion has to be per file. List them under **Configuration ->
  Files that shouldn't sync**, one per line, written like a `.gitignore`:
  names, `*` wildcards, `logs/` for a folder, `!` for an exception. Matching
  ignores case, so a rule written on a PC keeps working on a Steam Deck. Each
  device applies its own list, and a device without one is unaffected.
  **Snapshots still capture excluded files**, so a restore brings them back —
  excluding something stops it travelling, never stops it being backed up.
  From the command line, `opensave ignore <gameId> add <pattern>`, and
  `opensave ignore <gameId> test <path>` answers "would this sync?" without
  waiting to find out on the other device. Requested by RrOoSsSsOo.
  On a fleet where one device has not updated yet, the rule protects the
  updated one and leaves the other exactly as it was: the older device may
  still receive the file, because the alternative — hiding it from that
  device — would make it read the gap as a deletion and remove its own copy.
  Once both devices have the rule, the file stops travelling entirely.
- **A game whose save is split across folders is one game again.** Plenty of
  titles keep their save data in one place and their settings or mods in
  another, and the only way to cover both was to track the same game twice:
  two cards in the library, two conflicts to settle, two things to restore in
  step with each other. A game can now have as many save folders as it needs.
  Name each extra one under **Configuration -> Save locations** and it is
  synced, snapshotted, backed up and restored along with the main folder. Give
  it the same name on your other devices — the name is what the two sides
  match on, since the folder itself lives somewhere different on each machine.
  A device that knows a location's name but has no folder for it says so and
  skips it, rather than guessing where your files belong. Each folder also
  keeps its own sync history, so a settings folder both devices edited raises
  a question about the settings folder instead of holding the save hostage.
  A device on an older build is unaffected: it syncs the main save exactly as
  before and simply does not see the extra folders. Requested by tfe on
  Discord.

## [2.2.3] — 2026-08-14

The same emergency as 2.2.2, for the last time. The relay 2.2.2 moved everyone
onto was suspended a week later for the same reason, and this points the app at
one the project owns and pays for.

### Fixed

- **Internet sync works again, on `wss://relay.opensave.org`.** Both relays this
  app has shipped were free tiers, and both were switched off for exhausting a
  monthly allowance. A relay holds connections open and never idles, so it
  spends an allowance meant for services that sleep — that was never a hosting
  accident to wait out, and a third free tier would have ended the same way.

  The new address belongs to the project rather than to a host, and points at a
  rented machine. If it ever has to move again, that is a DNS record rather than
  a release: the last two moves each cost an emergency version and a banner
  asking every user to retype a setting by hand.

  Google Drive sign-in comes back with it, since the relay proxies that step —
  which is why signing in failed during both outages alongside pairing.

- **Anyone who typed in the temporary address is moved too.** During the second
  outage the website banner asked people to set the relay by hand. That address
  was never a shipped default, so it sits in settings looking like a deliberate
  choice; leaving it out of the migration would have stranded exactly the users
  who did what we asked, on a third free tier, waiting to be switched off.

  **If you set your own relay address, it is left exactly as it was.** Only
  installs still holding one of the three abandoned addresses are moved, so a
  self-hosted relay is never overwritten.

  No save was ever at risk: the relay stores nothing and writes nothing to disk,
  so anything on your machines was untouched throughout.

## [2.2.2] — 2026-08-12

An emergency release with one purpose: the public relay was suspended for
exceeding its hosting quota, and internet sync stopped for everybody using it.
This points the app at a working relay.

### Fixed

- **Internet sync works again.** The relay the app ships with,
  `opensave-relay.onrender.com`, was suspended by its host for running out of
  free quota — a relay holds connections open and so never idles, which
  consumes a month of free allowance by itself. Room-code pairing stopped
  finding devices, and Google Drive sign-in stopped too, because the same
  server proxies that step. The default is now a relay that is up.

  **If you set your own relay address, it has been left exactly as it was.**
  The change only moves installs still pointing at the suspended default, so a
  self-hosted relay is not overwritten.

  No save was ever at risk: the relay stores nothing and writes nothing to
  disk, so anything on your machines was untouched throughout.

## [2.2.1] — 2026-08-05

Mostly conflicts and backups. Three separate faults could raise a conflict on
a save the other device had never touched, a fourth could skip a conflict that
should have been raised, and a backup made from the command line could not be
restored onto a new machine at all.

### 💬 Community

- **OpenSave now has an official Discord: https://discord.gg/hvBv92DZvn** — come and say hello. It is the fastest way to get help with a save that will not sync, the right place to report a bug or ask for a feature, and where builds get discussed before they ship. If you have ever wanted to tell us what OpenSave should do next, this is where to do it.

### Added

- **Snapshots you take yourself are no longer thrown away by the ones the app
  takes for you.** Retention kept the newest few snapshots per branch
  regardless of where they came from, so in a game that saves often — Elden
  Ring, Dragonsword: Awakening — a play session's worth of automatic backups
  filled the whole allowance within minutes and pushed out the snapshot you
  took on purpose before a boss. Manual and automatic snapshots now have
  separate allowances, and **manual ones are kept forever by default**, so a
  burst of automatic backups can only ever replace other automatic backups.
  Set a limit for them per game in its Configuration tab, or for new games
  under Settings → Snapshot history; from the command line,
  `opensave game <id> set max-manual-snapshots <n>` and
  `opensave config set manual-snapshot-limit <n>`, where 0 means keep
  everything. Cloud backups follow the same rule, so your off-site copy no
  longer ends up thinner than the machine it is backing up. Existing games
  pick this up on upgrade without being reconfigured.
- **Beta builds can update to newer betas.** Installing a pre-release used to
  be a one-way door: the update check asks GitHub for the *latest release*,
  which deliberately skips pre-releases, so a beta was newer than anything it
  was offered and reported itself up to date until the final release overtook
  it — with no way forward but a manual download. Running a pre-release now
  follows the beta channel automatically, and **Settings → Updates** has a
  toggle for anyone on a stable build who wants to try what is coming. Either
  way the stable release is offered as soon as it is newer, so it is not a
  one-way door in the other direction either. From the command line,
  `opensave update` follows the same channel.
- **Tickboxes match the rest of the app.** Every checkbox and radio was the
  operating system's own square control in the operating system's own colour,
  sitting on cards built out of pills and rounded corners. They are now
  circles that fill with OpenSave's purple when you turn them on.
- **Sign in to Google Drive or Dropbox from the command line.** Cloud backup
  previously needed the desktop app to authorise it, which left a Steam Deck
  in Game Mode or a headless install unable to set it up at all. `opensave
  cloud connect`, `cloud setup`, `cloud status` and `cloud disconnect` now
  cover the whole flow, alongside pushing, pulling, listing and deleting
  cloud saves.
- **See a paired device's games, and what a conflict actually is, from the
  command line.** `opensave peers games <peerId>` lists what another device
  tracks, and `opensave conflicts` shows which files differ and on which
  side rather than only that a conflict exists.
- **Set a game's Steam App ID by hand.** Cover art and cross-device matching
  both key off the App ID, and a game the scanner could not identify had no
  way to be told. Name matching also now recognises titles whose folder name
  has lost its spaces.
- **Emulators installed on another drive are found.** The scan looked for
  each emulator's per-user data folder, which is where an *installed* one
  keeps its saves — and is on C: whatever drive the emulator itself is on.
  RetroArch, the Citra forks (Azahar, Lime3DS) and the yuzu forks (Eden,
  Suyu) are all commonly unzipped somewhere instead, and then keep their
  saves inside that folder, so anyone with their emulators on D: got nothing
  from a scan at all. Those installs are now recognised where they actually
  live: at the top of any internal drive, or inside a folder named for the
  collection ("Emulators", "Emulation", "Games"). Adding the folder as a
  custom scan path works too, and now offers the emulator's *save* folders
  rather than the whole install with its cores, BIOS and ROMs. Reported by
  Erakodo on Windows 11.
- **Dismiss a save location from the scan results.** A stale or wrong
  location can be excluded permanently instead of being offered every time
  you scan.
- **Linking a game to its copy on another device offers that device's
  games.** Linking previously meant knowing and typing the other machine's
  id for the game, which is not something anyone has to hand.
- **The Steam Deck plugin ships with every release.** It had to be built from
  source before, which is not much use on a Deck.
- **Retention limits appear in `opensave status --json`.** A headless install
  had no way to confirm what it had just set.

### Fixed

- **The conflict screen showed each save's total size instead of what differed.** The two panels reported how many files and bytes each side held altogether, which on a save where one file changed is the same number twice and settles nothing — the only account of what actually differed was the collapsed list underneath. Each panel now leads with what differs on that side, and how many files exist only there, with the whole-save totals kept underneath as context. A side with an empty save folder said "0 files · 0 B", which reads as a panel that failed to load rather than as a save that is missing; it now says so in words.
- **Conflicts on saves the other device had never touched, after sending it a
  change.** Each device remembers the last state both were known to share, and
  judges a conflict by whether both have since moved away from it. After
  sending a change, that shared point is only updated when the other device
  confirms it caught up — and that confirmation travels the network, where it
  can be lost. When it was, the shared point stayed frozen at a state neither
  device held any more, and once it is behind both of them, *every* later
  edit reads as both sides having changed. The next ordinary save prompted a
  conflict on a file the other device had not opened. The state handed over
  is now recorded, so the next sync can prove the change landed by seeing the
  other device holding exactly it, with no confirmation needed.
- **The same thing after the other device deleted a file.** A deletion is
  applied directly — the file is removed and that is the end of it — so no
  sync runs on the receiving side and nothing updated its record of the
  shared state, which went on describing a save that still contained the
  deleted file. It corrected itself whenever some later sync happened along,
  which is why this only showed up as an occasional conflict long after the
  deletion. The record is now brought up to date when the deletion is
  applied.
- **A conflict that should have been raised could be skipped, overwriting the
  other device's copy without asking.** The record of what was last sent was
  kept after it was no longer relevant, so if the other device later returned
  to that exact state — rolling back to one of its own snapshots does
  precisely that — it looked unchanged, and this device pushed over the
  rollback instead of stopping to ask. The record is now cleared as soon as
  the two devices are known to agree on something newer.
- **A backup made from the command line could not be restored onto a new
  machine.** `opensave backup export` with no games named fell back to an
  older archive format that stores snapshot files and nothing else — no
  names, no save locations — so restoring it onto a fresh install matched
  nothing, restored nothing, and said it had succeeded. It now writes the
  same archive the desktop app does. Restoring one also tracks the games it
  contains, instead of putting the files back and leaving the library empty.
- **A save folder containing a single file was restored one directory too
  high.** Restoring decides whether a save is a folder or a single file by
  looking at where it is going, and on a machine that has never held that
  game there is nothing there to look at. A folder holding one save — which
  is most of them — is indistinguishable from a save that *is* one file, and
  the file was written into the parent directory: the save came back, one
  level above where the game reads it, reported as restored. Backups now
  record which of the two it was.
- **`opensave add` never took the first snapshot it promised.** Tracking a
  game snapshots whatever is already there, in the background so the desktop
  app stays responsive. From the command line the process exited before that
  finished and took the snapshot with it, so every game tracked from the
  command line started with no history at all — the one snapshot most worth
  having, of the save before you started playing.
- **Changes made from the command line did not reach a running app.** Adding
  a game, removing one, or turning auto-sync off while the desktop app was
  open left the app unaware: the game was tracked but watched by nobody, so
  it got no automatic snapshots and no automatic sync until the app was
  restarted, with nothing on screen to say so.
- **`opensave backup export` never said what it had captured.** It read a
  count the server does not send, so every backup — full or empty — reported
  the same bare success. Importing one was equally silent about how much came
  back, or that nothing had.
- **Switching to a branch you had just created emptied the save folder.**
  Creating a branch recorded the name and nothing else, so the new branch had
  no state — and switching cleared the save location and then found nothing to
  put back. Every file disappeared, with no warning, which is indistinguishable
  from having lost the save. (It was recoverable: the outgoing branch is
  snapshotted first, so switching back restored it.) Creating a branch now
  opens a dialog asking what it should start from — **a copy of your current
  save**, which is pre-selected, or **a fresh start with no save**. Each says
  in full what it will do to your save folder, so an empty branch only clears
  it because that is what you chose. From the command line,
  `opensave branch <gameId> <name>` copies and `--empty` does not.
- **A failed backup no longer let a branch switch wipe the save anyway.**
  Switching snapshots the current save first, so the change can be undone —
  but if that snapshot failed, the failure was only written to the log and
  the switch carried on and cleared the folder regardless. The one situation
  where the backup mattered most, a full disk or a file the game still had
  open, was the one where it was skipped. A switch that cannot back up now
  stops and changes nothing.
- **A game could end up tracked twice after being linked.** Auto-tracking a
  peer's game checks whether that game is already linked to one here before
  creating anything, but the check and the creation were separate steps and a
  link written in between was seen by neither: the link found no entry to
  absorb because it did not exist yet, and the auto-track had already decided
  no link existed. The game then appeared a second time under the peer's id,
  beside the entry it had just been linked to. Both now happen as one step.
- **A snapshot could be left half-written when the app closed.** Snapshots are
  started from several places — the watcher as a game saves, a sync following
  the peer onto another branch, a safety copy before a restore — and shutdown
  did not wait for one in progress. It carried on writing into a folder that
  was going away and recorded itself against a database that had already
  closed, so the snapshot was never really taken and nothing reported it.
- **Two snapshots taken in the same millisecond lost one of them.** Snapshot
  identifiers are built from the clock, so a sync snapshotting several games
  at once, or an automatic backup landing beside a manual one, could collide.
  The second failed and the backup silently did not happen.
- **Cloud backups could be left empty or truncated.** A backup interrupted
  part-way left a partial file in the cloud that would be treated as a good
  copy; the app now finishes an upload before shutting down, and repairs a
  remote copy whose size does not match instead of skipping it.
- **Switch emulator saves were offered as one enormous entry.** The scanner
  presented the whole NAND profile tree rather than each game's own save, so
  tracking one game meant tracking all of them.
- **Beta versions past the ninth were treated as older than the ones before
  them.** Pre-release suffixes were compared as plain text, where "beta.10"
  sorts below "beta.9" because "1" precedes "9". Any beta series reaching
  double figures would have quietly stopped offering updates. They are now
  compared the way semantic versioning specifies, one identifier at a time and
  numerically where both sides are numbers.
- **Snapshot file sizes showed as 0 B, and restoring a single file did
  nothing.** Both were the command line reading fields by the wrong name —
  which produces an empty value rather than an error, so both looked like
  they had worked.
- **`opensave status --json` printed the ordinary status panel.** The flag
  was accepted and ignored, so anything scripting against it got a table of
  text where it expected JSON.
- **An update that could not be written reported success and then failed.**
  The check asked whether a temporary file could be created next to the app,
  which antivirus and Controlled Folder Access will happily allow while
  refusing the executable itself. It now attempts the exact file the update
  writes, and falls back to the installer when that is refused.

## [2.2.0] — 2026-07-28

### Added

- **Open a game's save folder from the app.** Every tracked game has a
  button that reveals its save location in Explorer, Finder or your Linux
  file manager — for checking what the scanner actually picked, or getting
  at a file by hand.
- **Match the same game across devices, even under different names.** A
  title tracked as "The First Berserker: Khazan" on one machine and a
  repack's folder name on another can now be linked, either automatically by
  Steam App ID or by linking the two entries yourself. App-ID matching is
  off by default, so two separate copies of the same game are never merged
  without you asking.
- **A completely rebuilt command line.** `opensave` is now a full headless
  client rather than a helper: auto-scan, tracking, pairing and approval,
  sync, conflict resolution, snapshots and branches, cloud backup, snapshot
  browsing and single-file restore, per-game settings, game linking, and
  running as a background service. It has styled output, a status panel on
  the bare command, shell completions for bash/zsh/fish, a man page, an
  installer on Windows and Linux, `--json` on every command for scripting,
  and `opensave update` to update itself. A Steam Deck in Game Mode or a
  headless server never needs the desktop app.
- **`opensave install` puts the CLI on your PATH from the binary itself.**
  The install scripts already did this, but the release also publishes the
  bare executable, and downloading that left you with a loose file to place
  and a PATH to edit by hand. Running `opensave install` now copies it
  somewhere permanent, sets up the `os` and `opensave-cli` aliases, and adds
  the directory to your PATH, so `opensave` works from any new terminal.
  `--dir` picks a different location.
- **Select several games at once.** Multi-select in the library for batch
  untracking, plus a "reset tracking" option that clears the library without
  touching your saves or snapshots.
- **Exclude folders from auto-scan.** Stale or wrong save locations can be
  dismissed permanently instead of being offered on every scan.
- **A Changelog page, and readable release notes.** The changelog lives
  under Settings in the sidebar, and the greeting after an update shows what
  changed since the version you were actually on.
- **Steam Deck: a rebuilt Decky plugin.** Sync, snapshot and resolve
  conflicts from Game Mode, with live sync progress and cover art in the
  panel, a daemon that starts itself, and a systemd service so syncing
  continues without opening anything.
- **Wider save detection.** Nine more emulators (PS1, PS4, Vita, Xbox,
  Dreamcast, 3DS and Switch forks), saves inside non-Steam Wine prefixes
  from Heroic, Bottles and Lutris, and save folders found by name inside a
  game's install directory.
- **Native Linux packages.** `.deb` and `.rpm` alongside the tarball and
  Flatpak.
- **A Support tab**, if you want to help fund the relay and the project.

### Changed

- **Large saves sync far faster and no longer load into memory first.**
  Blocks are written to disk as they arrive instead of being collected in
  full, so a 1 GB save no longer needs 1 GB of RAM before anything is
  written. Requests are pipelined rather than processed in fixed groups, and
  block data is compressed over the internet relay. A 40 MB save transfers
  in about a second on a LAN.
- **Auto-scan is quicker and quieter.** Cover-art fetches no longer hold up
  a scan, an unreachable Steam API costs one timeout instead of one per
  game, already-tracked saves are shown grouped below a divider rather than
  hidden, and shader caches are no longer offered as saves.
- **Cover art works on networks that block Steam.** When Steam's CDN can't
  be reached the app falls back to an image proxy automatically, and only
  warns about genuine connectivity problems rather than every game without
  published art.
- A sync interrupted by quitting the app is now cancelled cleanly instead of
  being left writing into the save folder during shutdown.

### Fixed

- **The Windows installer could rewrite unrelated parts of your PATH.** It
  set PATH through an API that hands back the *expanded* value and always
  writes a plain string back, so a PATH built from `%USERPROFILE%` or
  `%JAVA_HOME%` had those references replaced by whatever they pointed at
  during the install, and stopped following the variable afterwards. It also
  matched its own directory as a substring, so an unrelated folder with a
  similar name could convince it there was nothing to add. It now edits only
  the entry it owns and leaves the rest of the value as it found it.
- **Saves could be reported as conflicting when nothing about them
  disagreed.** A save's fingerprint covers its folders as well as its files,
  so a folder that existed on only one device was enough to make two
  otherwise identical saves look diverged — and a conflict would be raised
  asking which version to keep. There was nothing to choose between: the
  dialog had no differing file to name, so it listed none, and both sides
  showed the same file count, the same size and the same last-change time.
  A folder on one side only is now recognised for what it is and simply
  created on the other, as it always should have been. This is also why
  conflicts were appearing when the other device hadn't been touched.
- **The conflict dialog couldn't account for folders.** Where a real
  conflict involves a folder that exists on one side only, it is now listed
  alongside the differing files instead of being left out of the summary.
- **A device could stay online in the room while receiving nothing at all.**
  The relay gives every connected client a writer that drains its outbound
  queue. That writer stopped on any write error — including the send timeout
  a briefly stalled peer trips — while the reader kept accepting messages for
  it. Nothing drained the queue after that, so it filled, and every message
  bound for that device was dropped from then on. The device showed a healthy
  connection, kept sending its own heartbeats, and saw no peers and no syncs
  until something else closed the socket. The connection now closes when its
  writer stops, so the client reconnects instead of going quietly deaf.
- **A reinstalled device showed as offline forever.** Clearing a device's data
  gives it a new identity, and the pairing on the other machine still points
  at the old one — so its messages never match, and it sits at "offline"
  while plainly online and in the same room. Only unpairing and pairing again
  fixed it, with nothing on screen to suggest why. OpenSave now recognises
  this and says so, naming the device and the fix. It deliberately does not
  re-point the pairing on its own: pairing is what stops an unknown device
  reaching your saves, and adopting whatever turns up under a familiar name
  would give that away.
- **A paired device on both Wi-Fi and the internet relay could drop to
  offline while still connected.** Local discovery overwrote how the device
  was reached, quietly moving it out of the relay's care; when the local
  sighting then aged out, the device was marked offline even though the relay
  connection was live. Losing sight of a device on the local network now
  falls back to the relay instead of declaring it gone.
- **Auto-scan tracked the folder around your saves rather than the saves.**
  Steam and every Steam emulator keep the real save files in a `remote/`
  subfolder, with sync bookkeeping, achievements and playtime counters
  beside it; the scanner offered the parent. Those extra files change on
  every session independently on each device, so two machines diverged after
  every play with no save having changed — reported as both "it didn't find
  the exact save location" and "it's a bit glitchy". Containers wrapping a
  game's own save tree are unwrapped too.
- **Games matched across devices could agree what to sync, then fail to sync
  it.** App-ID matching and manual links were applied when a peer asked for a
  manifest and nowhere else, so the actual file transfer came back "Game not
  found" and no save data moved.
- **Pairing could complete on only one device.** The device starting the
  pairing tells the other which port to call back on, and a daemon that had
  fallen back to a different port advertised one nothing was listening on —
  so the approval succeeded on one machine and the other showed no paired
  devices at all. Internet sync kept working in that state, which made it
  look like a LAN-only fault. A callback that can't get through is now
  reported instead of passing silently.
- **The internet relay dropped every device every 15-30 minutes.** The host
  sleeps an idle instance and WebSocket traffic doesn't count as activity, so
  the relay went to sleep underneath live connections. Connected devices keep
  it awake now, reconnect with backoff instead of retrying in lockstep, and a
  routine reconnect no longer fills the activity log with warnings.
- **The relay could be taken down by a single stalled device.** Its outbound
  queue was bounded by message count while a message can be 16 MB, so one
  peer that stopped reading could make it buffer gigabytes.
- **A newer database no longer stops an older build from starting.**
- **Sync no longer guesses when two tracked games share an App ID.** Picking
  one could drop a peer's saves into the wrong folder, so it says so and lets
  you link the right pair yourself.
- Several save locations for the same game can be tracked separately.
- The auto-scan window no longer closes when you click into its search box —
  and the same fix applies to every other dialog.
- `opensave pair requests` shows which device is asking, instead of a bare
  id you had to approve blind.

## [2.1.1] — 2026-07-20

### Fixed

- **Conflict resolutions now stick.** Resolving a save conflict (Keep
  both / Keep mine / Keep theirs) records the agreed state so the same
  conflict can't re-appear on the next sync — fixing an endless
  re-prompting loop. "Keep mine" now also propagates your version to the
  peer instead of leaving the two devices permanently diverged.
- **Adding a game now shows up on your other devices immediately.**
  Tracking a game syncs it to paired peers right away (they auto-track
  it) instead of waiting for the periodic reconcile.
- **Untrack is now two-way and recoverable.** Untracking a game removes
  it on paired devices too and doesn't bounce back; re-tracking it on any
  device restores it on all of them.
- A peer that isn't tracking a game no longer produces an endless "Game
  not found" retry loop in the log.
- **Empty snapshots are caught, not silently backed up.** A snapshot
  with no files (almost always a mis-tracked save path) is flagged in
  Activity and never mirrored to the cloud. WebDAV uploads are verified
  after the fact, so a truncated/empty upload fails loudly.
- The in-app logo (title bar, About, boot screen) now shows the new icon.
- **Auto-scan no longer offers a game's whole install folder as its
  "save".** Games that keep their save file directly in the install
  directory (over 1,100 manifest entries — e.g. Sonic & Sega All-Stars
  Racing's `ssr_save.bin`) previously widened to the entire multi-GB
  install dir, which then got snapshotted and mirrored to cloud. The
  scanner now tracks the save file itself; single-file saves are fully
  supported by watch, snapshot, and sync.
- Save files sitting directly in broad folders like Documents are now
  offered as single-file saves instead of being skipped entirely.
- **Relay: large save transfers no longer kill the connection.** The
  relay's WebSocket message limit (32 KB by default) was far below a
  sync block (~2.7 MB), so every real transfer dropped the link and
  looped on reconnect-retry. The public relay is already fixed; this
  release carries the fix into the bundled `opensave-relay` and the
  in-app "host a relay" feature.
- **Handheld launch crashes fixed** (ROG Ally-class devices): WebKit's
  DMA-BUF renderer is disabled by default on Linux (it crashes on a
  range of GPU drivers; an explicitly set WEBKIT_DISABLE_DMABUF_RENDERER
  is respected), and the Flatpak moved to the GNOME 49 runtime, whose
  Mesa supports current handheld APUs. The tray icon now also works
  inside the Flatpak sandbox.
- Auto-scan no longer floods results with identical tiles from a busy
  Proton prefix (the "38× Persona 3 Reload" report): the precise
  manifest pass runs first, the coarse prefix listing defers to it,
  vendor/middleware folders are excluded, and entries keep their
  "(subfolder)" qualifier when renamed.
- **Content-based conflict detection.** Sync now records the manifest
  hash both devices verifiably held at each convergence (a merge-base,
  like git) and flags a conflict only when BOTH sides changed relative to
  it — replacing wall-clock mtime comparisons that had a blind window
  right after each sync under clock skew.
- Two devices that start with identical saves no longer hit a false
  "both sides modified" conflict on the first change: an in-sync check
  now records the shared state on both peers, not just the initiator.
- Unpairing a device now proactively notifies it (LAN and relay), so the
  other side stops treating you as paired immediately — no more ghost
  sync attempts or phantom "1 sync in progress" after an unpair.
- Sync progress can no longer stick at "0%" forever: a per-peer watchdog
  caps each sync pass, and the dashboard clears stalled sync indicators
  on its own (the backend retry loop still re-syncs automatically).
- Linux: the app window/taskbar icon now shows correctly, and the Linux
  tarball ships a launcher entry + icon with a one-line
  `install-desktop.sh` for app-menu integration.

### Added

- **Snapshot & branch management.** Delete individual snapshots or whole
  branches from a game's tabs, and a one-click "Clean up now" in Settings
  that prunes every game to its limit across all branches (and sweeps
  abandoned `conflict-*` branches left by resolved conflicts).
- **Snapshot retention controls.** A global default limit — now **20
  snapshots per game** — set in Settings, plus a per-game override in
  each game's Configuration tab. Retention now applies to every branch,
  not just the active one.
- **Yuzu-family Switch emulators.** Auto-scan now detects Suyu, Sudachi,
  Citron, and Eden alongside Yuzu and Ryujinx.
- **Choose-what-to-export save backups.** "Export saves…" now opens a
  picker listing every save on the machine — tracked games plus
  auto-detected ones — with select-all / tracked-only shortcuts. The
  .sscb file carries each game's current save AND where it belongs
  (paths stored in a machine-portable form, so a different PC or user
  account restores to the right place).
- **Two import modes.** "Add to snapshots" (the default) imports the
  saves into snapshot history without touching a single live file;
  "Overwrite current saves" restores everything onto disk — tracked
  games get a safety snapshot first, untracked targets get a safety zip
  in the backups folder before anything is replaced. The Activity tab
  records every game: what was restored, to which path, tracked or not.
- **Steam Deck: official Flatpak.** Every release now ships an
  `OpenSave.flatpak` that runs on stock SteamOS — no system packages, no
  lost install after SteamOS updates (the GNOME runtime provides the
  WebKit the app needs). SD-card saves (`/run/media`) are visible to the
  sandbox, and the in-app updater is Flatpak-aware (points at the new
  bundle instead of trying to self-swap the read-only install).
- **EmuDeck detection.** Auto-scan finds the `Emulation/saves` tree
  EmuDeck routes every emulator into — internal storage and SD card —
  offering each emulator as its own entry ("EmuDeck (retroarch)").
- **New app icon** — the pixel-art OS logo, across the app, installer,
  tray, and website.
- **System tray on Linux** (StatusNotifier/D-Bus): close-to-tray with
  Open / Sync all / Quit, matching Windows. On desktops without a tray
  host (stock GNOME without an extension), closing the window quits
  normally instead of stranding a hidden app.

## [2.1.0] — 2026-07-16

### Added

- **Linux & Steam Deck save detection.** Auto-scan is now platform-aware:
  - Emulator saves are found at their real Linux locations (native and
    Flatpak) — RetroArch, Dolphin, PCSX2, RPCS3, Ryujinx, yuzu, Citra,
    Cemu, PPSSPP.
  - **Proton prefixes are scanned**: games run through Proton store their
    saves in `steamapps/compatdata/<appid>/pfx`, and OpenSave now finds
    them (with the game's Steam cover art) — the bulk of Steam Deck saves.
  - The Ludusavi manifest resolves native Linux paths (`<xdgData>`,
    `<xdgConfig>`, `<home>`) and expands Windows-path entries inside each
    Proton prefix.
- The in-app updater is OS-aware: it installs the Linux tarball build on
  Linux (extracting the app binary) and the portable exe on Windows, and
  only ever applies a binary matching the running platform.


- Auto-scan now uses the community-maintained
  [Ludusavi manifest](https://github.com/mtkennerly/ludusavi-manifest)
  (sourced from PCGamingWiki): save locations for tens of thousands of
  games, detected purely by path — Steam, GOG, Epic, itch, and
  repack/cracked installs alike. A compressed snapshot (20k+ games,
  <1 MB) ships inside the binary, so scanning works instantly and fully
  offline; fresher manifest data downloads in the background at most
  once a week and takes precedence when present.
- More Steam-emulator/repack save locations detected: GSE (Goldberg
  fork), EMPRESS, Online-Fix, CPY, SmartSteamEmu, SKIDROW, and 3DM
  wrappers, alongside the existing Goldberg/CODEX/RUNE/Tenoke/FLT set.
- Large files are first-class: uploads and downloads stream from disk
  (memory use no longer scales with file size), Google Drive uses
  resumable uploads, and Dropbox/OneDrive switch to chunked upload
  sessions past their single-request limits — a 600 MB save moves
  through snapshot + cloud upload with ~1 MB of extra memory.
- Untracking a game now offers to delete its cloud snapshots too, so
  orphaned files no longer pile up in the provider.

### Fixed

- A save change made while a sync was already running is no longer lost
  until the periodic reconcile: the request queues a follow-up pass that
  runs when the active sync finishes (previously, deleting or changing a
  file mid-sync could silently skip propagation for minutes).
- Tracking a folder no longer blocks the app: path validation refuses
  nonexistent paths, drive roots, whole-profile/system folders, and
  OpenSave's own data directory with a clear message; the same folder
  can't be tracked twice; and the initial snapshot runs in the
  background (tracking a huge folder previously froze the API for
  minutes and could wedge the file watcher until restart).
- The file-watcher engine no longer holds its global lock during
  recursive directory walks — one slow watch can't freeze every other
  game's tracking operations.
- A snapshot no longer fails outright when a single file is unreadable
  (locked by the game or antivirus): unreadable files are skipped with
  a warning, and only a fully unreadable save is an error.
- Watcher auto-snapshots now push a live update to the dashboard.
- The "What's new" greeting no longer announces an update when only the
  build timestamp changed.

## [2.0.1] — 2026-07-15

First update delivered through the in-app updater. If you installed 2.0.0,
the update banner will offer this release — one click installs it.

### Fixed

- In-app update now works for installed (Program Files) copies: when the
  app can't replace its own files, it downloads the installer and launches
  it instead (UAC prompt) rather than failing with "Access is denied".
- A provider card (e.g. Local Folder) no longer shows "Connected" off the
  OAuth tokens belonging to a different provider.
- Non-app binaries (CLI, relay) report the correct version.
- GitHub releases are titled "OpenSave vX.Y.Z" instead of the bare tag.

### Notes

- Early 2.0.0 downloads predate the final 2.0.0 build; this release brings
  every install to a known-good state via the in-app updater.

## [2.0.0] — 2026-07-14

Complete rewrite of OpenSave from Node.js/Electron to **Go + Wails**: one small
native binary with no runtime to install. Wire-compatible with the original —
Go and JS devices sync together (same REST routes, P2P protocol, UDP discovery,
and relay envelope).

### Added

- Native desktop app (Wails webview) with a Hydra-style dark UI; system-tray
  background running.
- Update OpenSave from inside the app: one-click install from GitHub
  releases, or pull a newer build directly from a paired device ("Update
  from this device" on the Devices page) — no more copying the exe around.
- Release notes shown in the update banner, and the full changelog in the
  About dialog ("What's new").
- Activity log also written to `~/.opensave/opensave.log` for
  after-the-fact diagnosis.
- In-app styled confirmation dialogs replace the bare browser popups.
- Auto-scan for Steam, emulator, repack, Epic, GOG, and Unreal saves, shown as
  a browsable grid of vertical Steam cover art.
- Block-level delta sync (SHA-256, adaptive 64 KB–2 MB blocks) — only changed
  blocks transfer.
- Snapshot history with per-branch timelines, whole-save and single-file
  restore, and an automatic safety snapshot before every restore.
- Lineage-based conflict resolution (keep local / remote / both-as-branch).
- P2P over LAN (zero-config UDP discovery) and internet (relay room codes),
  with an option to self-host the relay.
- Cloud backup to Google Drive, Dropbox, OneDrive, WebDAV, webhook, or a
  local/NAS folder, with a per-game cloud snapshot browser.
- Cloud snapshot browser: cover-art tile grid (like auto-scan) with per-game
  drill-in, restore, delete, upload, live upload progress, and In
  cloud / Not uploaded filters.
- Google Drive snapshots now live in an auto-created "OpenSave" folder
  instead of the Drive root (override with a folder ID in Settings).
- Cloud mirroring is on by default; the toggle, Drive folder ID, and custom
  OAuth client IDs moved to Settings → Sync.
- In-app About dialog and an optional "update available" banner.
- First-run welcome with guided next steps.

### Fixed

- Cross-origin (CORS) preflight is handled, so tracking games from the UI no
  longer fails with "Failed to fetch".
- Cloud sync self-heals a revoked/expired OAuth token instead of falsely
  showing "connected", and prompts you to reconnect.
- Cover-art image error handling no longer risks a UI freeze; the sidebar,
  cards, and detail header fall back cleanly.
- Per-game view state no longer leaks between games in the detail view.
- A failed download could delete the original file on the sending device
  (sync lineage now only counts files verifiably present on both sides).
- Leftover `.opensave.tmp` files from interrupted transfers no longer sync
  to other devices; stale ones are cleaned up automatically.
- Antivirus briefly locking freshly-written files (especially `.exe`) no
  longer fails the sync — the final rename retries for several seconds.
- Save paths pointing at profile/system folders are refused with a clear
  message instead of failing every sync on a Windows junction.
- Resolving a save conflict no longer freezes the app during long
  transfers; progress updates during large files instead of sitting at 0%.
- Clear full-screen error (with Retry) when the window can't reach the
  background service, instead of endless "Loading…" panels.

### Security / safety

- Local and single-file restores now confirm before overwriting the current
  save (the current state is snapshotted first).
- The local API and dashboard remain loopback-only; relay traffic is limited
  to paired peers.

[2.3.0]: https://github.com/Liquid-co/OpenSave/releases/tag/v2.3.0
[2.2.3]: https://github.com/Liquid-co/OpenSave/releases/tag/v2.2.3
[2.2.2]: https://github.com/Liquid-co/OpenSave/releases/tag/v2.2.2
[2.2.1]: https://github.com/Liquid-co/OpenSave/releases/tag/v2.2.1
[2.2.0]: https://github.com/Liquid-co/OpenSave/releases/tag/v2.2.0
[2.1.1]: https://github.com/Liquid-co/OpenSave/releases/tag/v2.1.1
[2.1.0]: https://github.com/Liquid-co/OpenSave/releases/tag/v2.1.0
[2.0.1]: https://github.com/Liquid-co/OpenSave/releases/tag/v2.0.1
[2.0.0]: https://github.com/Liquid-co/OpenSave/releases/tag/v2.0.0
