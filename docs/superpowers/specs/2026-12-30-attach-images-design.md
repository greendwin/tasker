# Images on a ticket

Void: section "Freeing the space", the two weeks in "Non-goals" and the 14 days in "Sync", the `removed` state in "CLI", and the README line in "Constraints and checks"; see `2026-12-31-attach-files-design.md`.

Task: `d7/ee24358`. Approved by the user on 2026-12-30.

Changed by `2026-12-31-attach-files-design.md`: images become files, and nothing is deleted after two
weeks. Where the two differ, that one holds.

Marked **(call)**: decided by the writer, not by the user; open to change at review.

## Why

You see an issue, take a screenshot, and want it kept with the ticket until somebody, a
person or an agent, fixes it. Today a ticket is text only.

The user's main worry is size: the board keeps its whole history, so an image stored in it
stays for good, in every clone. The board is 3.8 MB on disk today; 100 screenshots would
about triple it. A screenshot is of little use once the issue is fixed, so its space must
come back.

## Goals

- From a screenshot in the clipboard to an image on a ticket in one key press in the TUI,
  while the ticket is being created too.
- A person opens or exports the images; an agent sees the pictures over MCP.
- Images travel with `tasker sync`.
- An image's space is freed after its ticket is closed.
- Nothing of it shows in `git log --all`, beyond the board commit every write makes.

## Non-goals

- Files that are not images; images on comments.
- Drawing images inside the terminal.
- Attaching over MCP: an agent with a shell runs `tasker attach`.
- Naming, replacing and removing in the TUI: the CLI does it.
- A mark in `tasker list` or the TUI tree for a ticket with images **(call)**.
- Settings for the size limit or the two weeks **(call)**.

## Anti-goals

- Image data reachable from the board's history. git-bug's own `files` would do that; they
  are not used.
- A board sync that fails, or an older tasker that breaks, because of an image.
- A ticket that names an image and gives no reason why it cannot be shown.

## Approaches

| | A. In the ticket's history | **B. Beside the board** | C. This machine only |
|---|---|---|---|
| How | git-bug's `files` | one git ref per image, the ticket names it | a folder inside `.git` |
| Synced | yes | yes | no |
| Space freed | never | after the ticket is closed | after the ticket is closed |
| Work | least | most: sync sends, fetches and cleans up | little |

**B, the user's pick**, after seeing that refs that point straight at a file stay out of
`git log --all`. A never gives space back, and C loses the image on another machine.

## Storage

- An image is a git blob, held by `refs/tasker/images/<blob hash>`, which points **at the
  blob**, never at a commit. Tested: `git log --all` skips it, a plain `git clone` does not
  fetch it, and push, fetch and `git gc` keep it.
- The ref is named by content, so it never changes, two clones never conflict over it, and
  the same picture on two tickets is stored once.
- The ticket names its images in reserved labels, one each **(call)**:
  `t:img:<number>:<blob hash>:<width>x<height>:<bytes>:<added, unix time>:<escaped name>`.
  Labels already sync, merge and undo; an older tasker hides a `t:` label it does not know
  and keeps it. Every record counts: unlike `t:parent:`, the last one does not win. A record
  that does not parse is ignored and kept.
- Attaching writes the blob and its ref first, then the label. A crash between them leaves
  an unnamed ref, which costs only space.

### Numbers

- A new image gets the number above the highest this ticket ever used, by its history, so
  removing or undoing one never shifts or reuses a number.
- When two clones gave out the same number, the image added first keeps it (then the lower
  hash) and the other gets the next free one. The board's heal writes it down **(call)**.

### Shrinking

- An image is stored as a PNG with at most 256 colours, in its original pixel size. On ten
  UI screenshots (git-bug's and pprof's) of 109–429 KB this gives 35–122 KB.
- Compared by eye, whole and zoomed: plain median cut turned the faint background of a
  panel into that of the page and left grey fringes on small coloured text. So the colours
  that fill areas are kept exactly, and the rest are split by how far apart they are more
  than by how many pixels they have. With that, panels, labels, icons and text edges look
  the same as before; only faint tints on the edges of zoomed letters differ.
- Whichever is smaller is stored, the shrunk image or the given file **(call)**.
- `--original` stores the file as it is.
- An animated PNG is stored as given, like a GIF, within the same limits.
- Accepted: PNG, JPEG and GIF, recognised by content, not by name **(call)**. Anything else
  is refused with the list of what is accepted.
- What would be stored may be at most 1 MB, `--original` too; a larger one is refused with
  its size and the limit. Images above 50 megapixels are refused before decoding **(call)**.

### Names

- A file gives its base name; the clipboard gives none; `--name` sets one.
- The ending follows the stored format: `shot.jpg` stored as PNG becomes `shot.png`.
- The same name twice on one ticket is allowed.
- A name can come from someone else's board. Folder parts, control characters and names a
  file system would refuse are taken out when it is set **and** when it is used.

## Freeing the space

- An image is **live** while an open ticket names it, and for 14 days after the last moment
  one did. Closing, cancelling, replacing, removing and undoing all start those 14 days;
  reopening the ticket within them keeps the image.
- Attaching counts as a use whatever the ticket's status: an image attached to a closed
  ticket lives 14 days from then **(call)**.
- That moment comes from the times in the board's history, so every clone with the same
  board reaches the same answer. Nothing new is stored for it.
- `tasker sync` deletes the refs of images that are no longer live, on the remote and here.
  It decides on the merged board, after the board itself was sent or received. Without a
  remote, attaching an image deletes the local ones **(call)**.
- A ticket can be gone from the board altogether: a deleted one, or a new one undone with
  `u`. For an image no ticket on the board names, the board's older commits are searched for
  the last one that did, and the 14 days run from there; so `U` still finds it **(call)**.
- A ref that no board commit ever named is left alone: another clone may be in the middle of
  sending it.
- The ticket keeps the record, and shows the image as `removed`.
- git frees the local space at a later `git gc`, two weeks or more after the ref is gone. A
  host such as GitHub reclaims it on its own schedule, but new syncs no longer download it.
- A ticket reopened after its image was deleted does not get it back, unless a clone still
  has it; the next sync from there sends it again.

## Sync

- Order: receive and merge the board, send the images its tickets name and the remote lacks, send
  the board, fetch the live images missing here, delete what is no longer live. Images go before the
  board so that a received ticket does not name an image nobody has sent.
- The image steps also run when the boards are already equal.
- Only images that a ticket on the board names now are sent, those of tickets closed less than 14
  days ago included: an image removed, replaced or undone, or whose ticket was deleted, before it
  was ever synced does not leave this machine. The 14 days go on deciding when a ref is deleted,
  here and on the remote. A clone with old refs does not bring deleted ones back.
  (changed after the final review)
- An image step that fails is a warning in the sync's result, and the board syncs all the
  same; the next sync tries again. Ctrl+C stops it like the rest of the sync.
- git receives nothing while an image ref has no readable object. The ref is dropped when the data
  is gone; a damaged file is set aside first, and the image fetched again. When the data is there
  but out of reach, the ref stays. A pack or an alternate that cannot be read counts as out of
  reach: git calls what is in it missing. The board arrives, with a warning, unless git needs what
  it cannot read: an object file that may not be opened, or a pack with the board in it. The error
  then says what became of the images. (changed after the final review)
- The output says how many images were sent and received, only when there were any **(call)**.

## CLI

`tasker attach <ref> [<file>]`: attach a file, or the clipboard image without one.

| Flag | |
|---|---|
| `--name <name>` | the image's name |
| `--original` | do not shrink |
| `--replace <number>` | put this picture in place of that one: same number, and same name unless `--name` |

`tasker images <ref> [<number>...]`: list the images, all or the given ones.

| Flag | |
|---|---|
| `--save [<path>]` | save them to a folder, the current one by default; a single image may be given a file name |
| `--force` | let `--save` overwrite files |
| `--open` | open them in the system's viewer |
| `--rename <name>` | rename the one given |
| `--remove` | take the given ones off the ticket; needs a number **(call)** |

- The user's examples must work as written: `tasker images d9 --save`,
  `tasker images d9 2 --save ~/tmp`, `tasker images d9 2 --save ~/tmp/other.png`. Cobra does
  not take an optional flag value after a space, so the path may have to be read as an
  argument.
- A path that is an existing folder, or ends in a slash, is a folder; else it is a file name.
- An image is saved under its name, or `<alias>-<short id>-<number>.<ending>` without one.
  Two of the same name in one run: the second becomes `shot-2.png`.
- An existing file is refused without `--force`, before anything is written.
- `tasker view` gets a section after the labels:

```
Images:
  1  login-overlap.png  1760x1067  83 KB  2026-12-30 14:02
  2                     1338x467   31 KB  2026-12-30 14:05
  3  old.png            removed
```

- An image that is not here is `removed` when it is no longer live, else
  `not on this machine; tasker sync gets it if the remote still has it`: a ticket reopened
  late can name an image that is gone everywhere **(call)**. `--save` and `--open` do the images they can, name
  the others with that reason, and then exit non-zero.
- The journal shows `image 1 added`, `image 1 removed`, `image 1 replaced`,
  `image 1 renamed` **(call)**.
- Refs and image numbers complete in the shell as refs do elsewhere.

## TUI

- `ctrl+v`, `alt+v` or `p`: attach the clipboard image to the task under the cursor. Marks are
  ignored, as for a comment **(call)**.
- `alt+v` is there for terminals that keep `ctrl+v` for their own paste, as Windows Terminal
  does by default; while a title is typed `p` is a letter, so it is the only other way in
  **(call)**. Everything below about `ctrl+v` holds for it too.
- `ctrl+v` while typing a **new** task's title: the image is held, the status bar says
  `1 image, added on enter`, and `enter` creates the task with it, as one step. `esc` drops
  it. Several presses hold several images. `p` types a letter there. While renaming a task,
  `ctrl+v` is refused with a message **(call)**.
- Dragging a file onto the terminal: a paste in the normal mode that is the path of one or
  more image files attaches them; any other paste is ignored, as today. Quoted and escaped
  paths are understood, and Windows paths under WSL.
- **A paste while a title is typed** is text, unless all of it is the path of image files that
  exist: then it is what `ctrl+v` would be there, held for a new task and refused while renaming.
  herdr turns `ctrl+v` on an image into such a paste, so without this the path would land in the
  title **(call)**. The name herdr makes up, `herdr-paste-<digits>.png`, is not kept: that image
  has no name, like any other from the clipboard **(call)**.
- `o`: open the images of the task under the cursor.
- `u` and `U` take back and redo an attach like any other change.
- The clipboard is read, and the image shrunk, in the background: the bar says
  `reading the clipboard…` and the TUI stays usable. The image goes to the task that was
  under the cursor at the key press. `enter` on a new task waits for an image still being
  read **(call)**.
- The details panel shows the same `Images:` section as `tasker view`.
- `ctrl+v p` and `o` are in the key window, which must still fit uncut at 80x24. The bar
  does not hint them **(call)**.

## Clipboard

| System | Read with |
|---|---|
| Windows, WSL | PowerShell; under WSL by its full path too, since it may not be on `PATH` |
| macOS | `osascript` |
| Linux | `wl-paste` on Wayland, `xclip` on X11 |

- On the user's WSL, asking PowerShell whether the clipboard holds an image took 1.3 s.
  Reading a real one has not been tried.
- Messages differ for: no image in the clipboard, and no way to read it here, which names
  the tool to install or says to attach a file. Over SSH the clipboard is the remote
  machine's; the help says so.

## MCP

- `view_tasks` stays text and gains an `## Images` section with the same lines. Its
  description tells the agent to look at the images before starting on a ticket.
- `view_images(task_ref, numbers?)` returns the pictures as MCP image content, each after a
  line of text with its number and name; without numbers, all of them. One that is not here
  gives its reason as text.
- They are apart because pictures fill an agent's context, and an agent views several
  tickets to find one.

## Safety

- Images from a board are someone else's data. Only content recognised as an accepted format
  is opened, with an ending that matches it.
- On a public repository a synced screenshot is public, like the ticket's text, and removing
  it does not take it back. The README says so.

## Constraints and checks

- Go only, `CGO_ENABLED=0`, Linux, macOS and Windows.
- GitHub accepts a ref that points at a blob: tested on 2026-12-30 with a tiny ref on this
  repository's remote, which was pushed, listed, fetched back as a blob and deleted.
- **Tried on 2026-12-30** with a real screenshot, on WSL in herdr, in the key modes of the tree and
  of a title: `alt+v` arrives, and the image is read from the Windows clipboard in 0.5 to 1.2 s
  (887x182, 22,674 bytes). `ctrl+v` does not arrive as a key: herdr saves the image and pastes the
  file's path, with a space after it. A dragged file arrives the same way, as a Linux path.
- The README covers the commands, keys, the 256 colours and the two weeks.

## Left to the builder

Package layout, how colours are picked, how the last use is computed from history, wording
not quoted here, and how a file is handed to each system's viewer.
