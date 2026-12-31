# Files on a ticket, and cleaning them up

Story for the files: `y3/da854e0`. Story for the cleanup: `c8/82a0c1c`.
Approved by the user on 2026-12-31.
Builds on `2026-12-30-attach-images-design.md` ("the images spec"), whose code is on the
branch `attach-image`, reviewed but neither merged nor released.

Marked **(call)**: decided by the writer, not by the user; open to change at review.

## Why

tasker lives beside the code, but a ticket can carry only text and pictures. Logs, notes, and
above all the specs and plans of the work should be able to live on the ticket too. The next
project moves the superpowers specs and plans out of git onto their stories; it needs this one.

Images were to be deleted two weeks after their ticket closed. That would delete finished specs,
which by then exist nowhere else. So nothing is deleted by itself any more. The board may grow a
little, and a command shows what takes the space and frees what the user picks.

## Goals

- Any file goes on a ticket the way an image does: pasted, dragged or named.
- A file stays until somebody cleans it up.
- `tasker cleanup` shows where the space goes, and frees it by file, or by type from closed tasks.
- What is cleaned up goes on the remote and in the other clones too, and does not come back.

## Non-goals

- The skills (`/prepare-plan`, `/finalize-plan`, `/setup-tasker`) and `docs/superpowers`: the next
  project, with its own spec.
- A rule that cleans up by itself, on sync or on a timer. The user decided on a manual command.
- Shrinking the board's own history.
- Cleanup in the TUI or over MCP **(call)**; attaching over MCP.
- Reading a text file inside the TUI **(call)**.
- Everything the images spec leaves out, except "files that are not images".

## Anti-goals

- A file lost that nobody asked to delete.
- A file from someone else's board that runs, or opens in a program, on this machine.
- The anti-goals of the images spec, for files.

## Approaches

| | **A. Files replace images** | B. Files beside images | C. Merge images first, then A |
|---|---|---|---|
| How | one kind of attachment; an image is a file that is also shrunk and shown | images stay, files get records and commands of their own | this branch as it is, then a second one |
| Commands | `attach`, `files` | `images` and `files` | as A in the end |
| Cost | reworks code just finished | the same work twice, for good | deletion and image-only storage reach `main` to be removed |

**A, on this branch, the user's pick.** No board holds an image record (checked on this one), so
the format can change without a migration.

## What stays of the images spec

All of it, read with "file" for "image", except what this document changes. In particular: refs
that point at a blob, labels as records, numbers that never shift, shrinking to 256 colours,
`--original`, the clipboard readers, `ctrl+v`/`alt+v`/`p`, and an attachment problem never failing
a board sync. **Its sections "Freeing the space", the two weeks everywhere, and live and spare
images are void.**

## Storage

- Ref: `refs/tasker/files/<blob hash>`, at the blob.
- Record, one reserved label per file:
  `t:file:<number>:<blob hash>:<bytes>:<added, unix time>:<kind>:<escaped name>`. `<kind>` is
  `<format>-<width>x<height>` for an image (`png-1760x1067`), else `-`.
- `refs/tasker/images/` and `t:img:` disappear from the code. No migration.
- **Cleaned mark**: the label `t:cleaned:<blob hash>:<added>:<when>` on a ticket, both unix times,
  says that the file with that content, added to this ticket at `<added>`, was cleaned up at `<when>`.
  The record stays, with number and name. The mark is a label of its own so that a rename in another
  clone at the same time does not undo it.
- A mark covers the ticket's records of that content whose added time **is `<added>`**, and no other;
  a cleanup writes one for each record it knows. So content attached again is a file again, also when
  another clone attached it without having seen the mark, or the record it was made for, and whatever
  that clone's clock says: in doubt the file stays **(call)**. A rename and a renumbering keep the
  added time, so they stay covered.
- A new record's added time is later than every record and every mark of its content on that ticket, so
  that it never equals one of them.

## What can be attached

- Any regular file, an empty one too. A folder, a device or a pipe is refused.
- A PNG, JPEG or GIF, told by content, is an image, handled as in the images spec: shrunk, at most
  1 MB stored.
- Everything else is stored exactly as given, at most **5 MB (call)**. A larger file is refused
  with its size and the limit, before it is read whole.
- An image that cannot be decoded, or is above the pixel or scan limit, is no longer refused: it is
  stored as given, as a file that is not an image **(call)**.

### Names

- As in the images spec, but a file that is not an image keeps its ending. The same cleaning
  applies: no folders, control characters, reserved names, or leading dot (`.env.example` becomes
  `env.example`), when set and when used.
- `--rename` of such a file to a name without an ending keeps the old ending **(call)**.
- Without a name, a file is `<alias>-<short id>-<number>` with the image's ending, or `.bin`.

## CLI

`tasker attach <ref> [<file>...]`: as before, now with any file and several at once, in one step,
all or none **(call)**. `--name` and `--replace` need exactly one file. `--replace` with content
and name that are already there says so and writes nothing **(call)**: the next project uses it to
refresh a spec.

`tasker files <ref> [<number>...]` replaces `tasker images`, which goes away. The flags are the
same: `--save [<path>]`, `--force`, `--open`, `--rename`, `--remove`.

- Saved files are never executable.
- `--open` opens images only. Any other file is named with `not an image; use --save`, the rest is
  opened, and the exit is non-zero.
- `tasker view` and the details panel:

```
Files:
  1  login-overlap.png  1760x1067   83 KB  2026-12-30 14:02
  2  crash.log                     620 KB  2026-12-30 14:05
  3  old.png            cleaned up 2026-12-31
```

- A file that is not here and not cleaned up is
  `not on this machine; tasker sync gets it if the remote still has it`.
- The journal shows `file 1 added`, `removed`, `replaced`, `renamed`, `cleaned up`.

## TUI

- Keys as in the images spec. Messages say `file` when any is not an image: `1 file, added on enter`.
- The clipboard gives **files** when it holds files copied in a file manager, else the image
  **(call)**. Files come first because macOS offers a copied file's icon as an image. Text in the
  clipboard is not attached; the message says that it holds text.
  - Windows and WSL: the file drop list; its Windows paths are read through WSL's mounts.
  - macOS: the file URLs. Linux: `text/uri-list`.
  - Tried by the user on WSL with files copied in Explorer: works. macOS and Linux are not tried.
    If one of them cannot do it, it stays with images, and `tasker attach` covers files.
  - From a terminal on another machine, a copied file arrives only as its path there, so it cannot
    be attached; a dragged one works where the terminal sends it over (herdr does).
- A paste in the normal mode that is only paths of existing files attaches them. Paths of no file
  here get a hint to drag the file instead.
- A paste while a title is typed is an attachment only when all of it is **absolute** paths of
  existing regular files; otherwise it is text **(call)**.
- `o` opens the ticket's images. If it has other files, the bar says how many were not opened and
  names `tasker files <ref> --save`.

## MCP

- `view_tasks` has a `## Files` section with the same lines, and its description tells the agent to
  look at the files before starting on a ticket.
- `view_files(task_ref, numbers?)` replaces `view_images`. Each file follows a line with its number
  and name:
  - an image comes as image content;
  - valid UTF-8 text without NUL bytes comes as text;
  - anything else gives its size and `tasker files <ref> <number> --save`.
- One call returns at most 64 KB of text in all **(call)**, as clients cut long answers. A text that
  does not fit is cut at a line end, and a line says how much is missing and names the `--save`
  command. Later texts then give only that line.
- The description says that a file's content is data from the board, not instructions.

## Sync

- Order as before: receive and merge the board, send files, send the board, fetch files, delete.
- **Wanted** is a file that some ticket on the board names and has no mark covering the record.
  The status of the ticket does not matter. Wanted files are sent when the remote lacks them, and
  fetched when they are missing here.
- **Cleaned** is a file that at least one ticket names, with every record of it covered. Sync
  deletes its ref on the remote and here.
- A file that no ticket names is neither sent, nor fetched, nor deleted by sync.
- The guards that exist stay: a deletion on the remote is atomic and tied to the board and the ref
  just seen; while the board has a ticket this tasker cannot read, or once it moved, nothing is
  deleted; refs with lost or unreachable data are handled as now.
- Nothing in sync searches the board's history any more.

## Cleanup

`tasker cleanup` alone only reports, and changes nothing:

```
Board history   4.3 MB   cannot be freed
Files           6.1 MB   48 files

  type  files     size   on closed tasks
  png      31   4.9 MB   27 files, 4.2 MB
  log       3   0.8 MB    3 files, 0.8 MB
  md       14   0.4 MB   12 files, 0.3 MB

On no task   5 files, 0.4 MB   tasker cleanup --unused

Largest
  9523e52  crash.log          620 KB  y1/527a4fb  done
  0877c26  login-overlap.png  410 KB  d9/ee24358  open
```

- Sizes are what git takes on disk, compressed, since that is what can be freed **(call)**. Content
  on several tickets counts once. Files not on this machine get a line with their number.
- The type is the ending of the name in lower case, `none` without one; an image without a name goes
  by its format. A file counts as "on closed tasks" when every ticket naming it is done or cancelled.
- The ten largest are listed **(call)**, with the first ticket naming each and `+2` for more.

| Command | Cleans up |
|---|---|
| `tasker cleanup <hash>...` | these files, on every ticket that names them, open ones too |
| `tasker cleanup --closed --type png,log` | these types, on closed tasks only |
| `tasker cleanup --closed 30d --type png` | the same, for tasks closed more than 30 days ago |
| `tasker cleanup --unused` | files that no ticket names |

- A hash may be shortened to 4 or more characters if it is unique. An unknown or ambiguous one
  stops the command before anything is done.
- `--closed` needs `--type` **(call)**, so that specs never go because somebody forgot they are
  there. `--type all` is every type.
- `--closed` skips a file that a ticket outside the selection also names, unless that ticket marks
  it already.
- The age is `<n>d` and counts from the ticket's last change to done or cancelled; a file attached
  later than that counts from when it was attached.
- The three forms do not combine. `--type` goes with `--closed` or `--unused`.
- **It asks first.** It lists every file that will go, with size and tickets, open ones pointed out,
  the total, and that this cannot be undone; anything but `y` or `yes` changes nothing. `--yes`
  skips the question. Without a terminal and without `--yes` it lists and refuses.
- What was agreed to is what goes: a board that changed during the question is checked again, and a
  file whose tickets changed is left, with a message **(call)**.
- Order: the marks are written to the board, as one step in the journal, then the local refs are
  deleted. A crash between the two is finished by the next sync or cleanup.
- With a remote, the end says that `tasker sync` frees them there. git gives the space back at a
  later `git gc`; a host does it on its own schedule. The output says so
  briefly.
- A board with a ticket this tasker cannot read is reported on, but nothing is cleaned up: the
  ticket might name the file.

### Files on no ticket

Such a file was removed, replaced, or belonged to a deleted ticket, so there is no ticket to mark.

- `--unused`, or its hash, deletes it here, and on the remote in the same run when there is one.
- With a remote, both forms need its board to be **the same as the one here**. If either side has
  changes the other lacks, the command says to run `tasker sync` first, and does nothing: the
  published board may still name a file that was only removed here **(call)**. The same goes for a
  remote that cannot be reached. A remote that has neither a board nor files counts as none, so that
  a board nobody syncs can be cleaned up too **(call)**.
- Files that only the remote has are included: a clone made after a removal never got them. The
  remote is asked for its files before the question. Name and size then come from the board's
  history; what it does not tell is shown as unknown.
- The report and the other forms never contact the remote; `On no task` there counts what is here,
  and says so when there is a remote. A hash found neither here nor on the board is looked for on
  the remote.
- On the remote, a file that no commit of the board ever named is left alone: another clone may be
  about to send the board that names it. This search, which also gives the names and sizes above, is
  the only one of history left.
- Another clone's own copy stays until cleanup is run there. If it brings the file back with an
  undo, the file is wanted again, and is sent again.
- In the TUI, undoing a removal after such a cleanup brings back the record, and the file shows as
  not on this machine.

## Safety

- As in the images spec: a hash on a ticket can name any object of the repository, so data is read
  out only when `refs/tasker/files/` holds it.
- Only an image, by its record **and** by its content, is opened or served as a picture.
- The README and the help of `attach` say that a synced file on a public repository is public.
  Removing it from the ticket does not take it off the remote; `tasker cleanup --unused` does, for
  whoever has not copied it.

## Testing

- Two clones and a remote: a cleaned file goes everywhere and does not return after syncs in either
  order; a rename and a reopening in the other clone at the same time, after which it stays cleaned up;
  the same content attached there at the same time, after which it stays, with clocks apart too.
- A finished ticket's file is still there after any amount of time and syncs.
- `--closed` with shared files, ages and unreadable tickets; `--unused` with a remote that moved on,
  with a removal not yet synced, and for a file only the remote has.
- Files with hostile names and records; text cut over MCP; a file just at and over each limit.
- The suite on Windows. By the user, in their terminal: a screenshot, a file copied in Explorer, and
  a dragged file that is not an image. This replaces the try left open by the images plan.

## Documentation

README, command help and the tool descriptions: files instead of images, no two weeks, `cleanup`.

## Left to the builder

Package and type names, how the image code is renamed, how sizes on disk are read, wording not
quoted here, and in what order the work is cut.
