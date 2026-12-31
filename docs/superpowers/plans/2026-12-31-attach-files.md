# Files on a Ticket, and `tasker cleanup` Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Any file goes on a ticket as an image does today and stays until somebody cleans it up;
`tasker cleanup` shows what takes the space and frees what the user picks.

**Architecture:** The image code on this branch becomes file code: one record, one ref namespace,
one set of commands. The two-week lifetimes go; what sync sends, fetches and deletes follows from
the labels of the board as it is (`task.FileUses`). A cleanup writes marks on tickets, and the
marks travel by sync. Preparing a file moves to a new leaf package, `attachment`, over `picture`.

**Tech Stack:** Go, git-bug v0.12.0, go-git v5, cobra, bubbletea v2, MCP go-sdk. No new module.

**Spec:** `docs/superpowers/specs/2026-12-31-attach-files-design.md`, over
`docs/superpowers/specs/2026-12-30-attach-images-design.md` ("the images spec"). Read the first
whole before any task: tasks name its sections and do not repeat them.

## Global Constraints

- Go only, `CGO_ENABLED=0`, Linux, macOS and Windows. git 2.29 is enough.
- Refs: `refs/tasker/files/<blob hash>`, at the blob. Only refs named by the hash they point at, and
  which point at a blob, are touched or used. Data is read out only when such a ref holds it.
- Record: `t:file:<number>:<blob hash>:<bytes>:<added, unix time>:<kind>:<escaped name>`, `<kind>`
  being `<format>-<width>x<height>` or `-`. Mark: `t:cleaned:<blob hash>:<added>:<when>`.
- `t:img:` and `refs/tasker/images/` disappear from the code. No migration.
- Limits: an image 1 MB stored, any other file 5 MB (`5 << 20`), 64 KB of text per MCP call. No settings.
- Nothing is deleted except by `tasker cleanup`, and by a sync that follows its marks. Nothing is
  deleted while the board has a ticket this tasker cannot read.
- An attachment problem never fails a board sync, and never breaks reading a ticket.
- Only `internal/gitbug` imports git-bug and go-git. `internal/tui` does not import `internal/app`.
- Text from a board is filtered with `render.StripControl` before it is printed.
- Tests run with `t.Parallel()`; seams are fields of the test's own object (`env`, `App`,
  `SyncOptions`), not package variables. A new package whose tests make repositories has a
  `TestMain` calling `testrepo.Main`.
- Never run `tasker done`. Nothing is pushed to `origin`; tests use local remotes. Never read the
  user's clipboard or start a viewer on their desktop.
- Commit messages end with `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`.

## Review Focus

- Two files called `Makefile` on one ticket, saved together: `Makefile` and `Makefile-2`, no crash on
  the missing ending. (Task 3)
- Attaching or `--replace`-ing the very content that was cleaned up: the file is back, also after a
  sync. (Task 2)
- Several files copied, one of them a folder or too large: nothing is attached, and the message names
  the one in the way. (Task 5)
- A long text that is one single line (minified JSON): cut between characters, not returned empty or
  whole. (Task 7)
- A board nobody syncs in a repository that has a remote for its code: `--unused` works. (Task 10)

## Files

| Path | Holds |
|---|---|
| `internal/task/file.go` (was `image.go`) | the record, numbers, states |
| `internal/task/cleaned.go` (new) | the mark, coverage, `FileUses` |
| `internal/attachment/` (new) | preparing any file; `name.go` moves here from `picture` |
| `internal/gitbug/file.go`, `syncfiles.go` (were `image.go`, `syncimages.go`) | refs and data; sync |
| `internal/gitbug/filehistory.go` (new; `imagelife.go` goes) | what only history tells, for cleanup |
| `internal/gitbug/remotefiles.go`, `diskuse.go` (new) | the remote's files; sizes on disk |
| `internal/app/file.go` (was `image.go`), `cleanup.go` (new) | attach and read; plan and run a cleanup |
| `internal/render/file.go` (was `image.go`), `cleanup.go` (new) | `Files:` lines; report and list |
| `internal/cli/files.go` (was `images.go`), `cleanup.go` (new) | commands |
| `internal/mcpserver/file.go`, `internal/tui/files.go` (were `image.go`, `images.go`) | tool; TUI |

---

### Task 1: Images become files: names, record and ref (e3/7720b6f)

A change of names and formats only: what can be attached, and when it is deleted, stay as they are.
Spec §Storage (ref and record), §CLI (`files`), §MCP (tool name).

**Files:** rename as in the table, with their tests (`git mv`); modify every file of
`grep -rlE '[iI]mage' internal`; not `internal/picture`.

**Interfaces — produces:**

```go
// package task
const FilePrefix = "t:file:"
type File struct {
	Number, Bytes, Width, Height int
	Format string // of an image, as in the record ("png"); "" for any other file
	Hash   string
	Added  time.Time
	Name   string
}
func (f File) Label() string
func ParseFile(label string) (File, bool)
func (f File) IsImage() bool
// Task.Files, Task.FileNumbered(n), FileState, FileHere, FileAway, FileRemoved, FileTooLarge,
// FileContent (was ImageFile), MissingFile; TaskChange.FilesAdded, FilesRemoved
```

Elsewhere `Image` becomes `File` in the names of what handles attachments (`App.AttachFiles`,
`ReplaceFile`, `RenameFile`, `RemoveFiles`, `Files(ref, numbers)`, `FileState`, `RefreshFiles`;
`Repo.StoreFile`, `HoldFile`, `ReadFileData`, `FileRefs`, `DropFiles`; `render.FileLines`;
`SyncResult.FilesSent`, `FilesReceived`; `NoFileError`). What is about pictures as such keeps its
name: `desktop.ReadImage`, `OpenImages`, `picture`.

- [ ] **Step 1: Write the failing tests** in `internal/task/file_test.go`:

```go
png := File{Number: 1, Bytes: 9, Width: 3, Height: 2, Format: "png", Hash: h, Added: time.Unix(5, 0), Name: "a b:c.png"}
png.Label() == "t:file:1:"+h+":9:5:png-3x2:a%20b%3Ac.png"   // and ParseFile gives png back
log := File{Number: 2, Hash: h, Added: time.Unix(5, 0), Name: "crash.log"} // 0 bytes
log.Label() == "t:file:2:"+h+":0:5:-:crash.log"
```

  `ParseFile` refuses: number 0; kinds `png`, `png-3`, `png-3x`, `-3x2`, `PNG-3x2`, `--`, empty; a
  format that is not 1 to 10 of `a-z0-9`; a time above `1 << 40`; an upper-case hash. It takes
  `webp-3x2`: a newer tasker may store it.
- [ ] **Step 2:** `go test ./internal/task` → FAIL, undefined.
- [ ] **Step 3: Implement**, renaming the rest. The user sees `file` for `image` in the view section
  (`Files:`), the journal, `tasker files` with its help and errors, `sync`'s report, the MCP tool
  `view_files` and the `## Files` section. The TUI's texts and the `attach` help wait for Tasks 4 and 6.
- [ ] **Step 4:** `go vet ./...` with `GOOS` linux, windows and darwin; `go test ./...` → PASS.
  `grep -rnE 't:img:|tasker/images' internal` → nothing.
- [ ] **Step 5: Commit** `refactor: images on a ticket become files (y3/da854e0)`.

### Task 2: Nothing expires; marks say what was cleaned up (m9/5b56cb8)

Spec §Storage (mark), §Sync.

**Files:** create `internal/task/cleaned.go`, `cleaned_test.go`; modify `internal/task/labels.go`,
`task.go`, `board.go`, `journal.go`; `internal/gitbug/syncfiles.go`, `sync.go`, `journal.go`; delete
`internal/gitbug/imagelife.go` (Tasks 9 and 10 take `lastStatusChange` and the `git log` options of
`imageNamedAt` from history); modify `internal/app/file.go`, `sync.go`, `internal/render/file.go`, `journal.go`.

**Interfaces — produces:**

```go
// package task
const CleanedPrefix = "t:cleaned:"
type CleanedMark struct {
	Hash          string
	Added, When time.Time // covers the record of Hash added at exactly Added
}
func (m CleanedMark) Label() string
func ParseCleaned(label string) (CleanedMark, bool) // both times at most 1 << 40

// Task.Cleaned []CleanedMark
func (t *Task) CleanedAt(f File) (when time.Time, ok bool) // the mark that covers f
func (t *Task) NextAdded(hash string, now time.Time) time.Time // later than its records and marks of hash

// FileUses is what a board makes of the files it names, by hash.
type FileUses struct {
	Wanted, Cleaned map[string]bool
	// Settled is false while a ticket cannot be read: it might name any file.
	Settled bool
}
func UsesOf(snaps []Snapshot, unreadable int) FileUses

type MissingFile struct { File File; State FileState; Cleaned time.Time }
// FileRemoved becomes FileCleaned. FileLife, ImageKept and the lives go.

// package gitbug: SyncOptions.FileUses func() (task.FileUses, error) replaces ImageLives
// package render
func MissingReason(m task.MissingFile) string
func FileLines(t *task.Task, state func(task.File) task.FileState) []string
```

- [ ] **Step 1: Write the failing tests** in `internal/task/cleaned_test.go`:
  - `TestCleanedMark`: label `t:cleaned:<h>:5:9` both ways; other shapes refused and hidden, no error.
  - `TestCleanedAt`: `Added` 5 covers a record added at 5, not one at 4 or 6, nor another hash at 5; of
    marks (5, 8) and (5, 9) the date shown is 9; it holds after a rename and after renumbering.
  - `TestNextAdded`: now 10 → 10; with a record at 10 → 11; with a mark of a record at 20 → 21.
  - `TestUsesOf`: named on a closed ticket → Wanted; covered on one and not on another → Wanted; covered
    on both → Cleaned; in a `t:file:` label that does not parse, beside a covered record → neither.
- [ ] **Step 2: Write the failing sync tests** in `internal/gitbug/syncfiles_test.go`, two clones and a
  remote:
  - `TestSyncKeepsAClosedTicketsFile`: closed for 400 days, three syncs: the ref is in all three places,
    and a fresh third clone gets it.
  - `TestSyncDeletesACleanedFile`: marked in A; A, B, A, B sync: gone in all three places; again with B first.
  - `TestSyncCleanedAgainstRename`: B renames, renumbers and reopens at the same time: still gone after both sync.
  - `TestSyncCleanedAgainstAttach`: B attached the same content to the same ticket **before** the mark was
    made, unsynced: the file is in all three places, with B's clock an hour behind and an hour ahead; also
    when B had not seen A's record either.
  - `TestSyncLeavesUnnamedFiles`: a ref no ticket names is not sent, fetched, or deleted.
  - `TestSyncDeletesNothingUnsettled`: a ticket of a newer tasker on the board → nothing deleted.
  - Keep every test of refusals, leases, lost objects and mending; turn those about ages into these.
- [ ] **Step 3: Write the failing app tests** in `internal/app/file_test.go`: `TestAttachCleanedAgain`
  and `TestReplaceCleanedWithItself`: after a mark, the same content is `FileHere` and Wanted, the old
  record is `FileCleaned`, also after a sync; `TestAttachDeletesNothing`: without a remote, refs of
  removed files stay after an attach; `TestUndoAttachKeepsAMark`: undoing an attach leaves the mark.
- [ ] **Step 4:** Run the three packages → FAIL.
- [ ] **Step 5: Implement.** Sync steps keep their order and guards. Sent: held, Wanted, not on the
  remote. Fetched: Wanted, not held, on the remote. Deleted: Cleaned, only when Settled; before each
  batch the uses are read again, as `stillDead` does now. `App.FileState` needs no search and no memory of lives.
  The journal shows a step that adds a mark as `file 1 cleaned up`, by the numbers it covers, and hides
  a mark that covers nothing. Reasons: `cleaned up 2026-12-31`, and
  `not on this machine; tasker sync gets it if the remote still has it`.
- [ ] **Step 6:** `go test ./...` → PASS; `grep -rnE 'ImageKept|two weeks|14 \* 24' internal` → nothing.
- [ ] **Step 7: Commit** `feat: files stay until a mark says they were cleaned up (y3/da854e0)`.

### Task 3: attachment: any file, its limits and its name (s6/fbc3407)

Spec §What can be attached, §Names.

**Files:** create `internal/attachment/attachment.go`, `attachment_test.go`; `git mv` `picture/name.go`
and its tests there; modify `internal/picture/picture.go`, `internal/app/file.go`, `internal/tui/files.go`,
`internal/cli/attach.go`, `tui.go`.

**Interfaces — produces:**

```go
package attachment

const MaxFile = 5 << 20

// Prepared is a file ready to store. Format is "" and the size in pixels 0 unless it is an image.
type Prepared struct {
	Data          []byte
	Format        picture.Format
	Width, Height int
	Name          string // safe; "" for none
}
func (p Prepared) IsImage() bool
func Prepare(data []byte, name string, original bool) (Prepared, error)
// Limit is how large a file may be to be read, by how it starts: 50 << 20 for an image, else MaxFile.
func Limit(start []byte) int64
func SafeName(name string, f picture.Format) string // f "": the name keeps its ending

// package picture: ErrNotShown marks Prepare's errors that make it an ordinary file: cannot be
// decoded, too many pixels, too many scans. Too large once shrunk is not one of them.
var ErrNotShown error
```

- [ ] **Step 1: Write the failing tests:**
  - `TestPrepareAnyFile`: `"\x7fELF…"` named `a.out` and an empty `empty.txt` come back byte for byte,
    `Format == ""`; exactly `MaxFile` bytes pass; one more gives an error with the size and `5 MB`.
  - `TestPrepareBrokenImage`: a PNG cut in half, and one whose header claims 10000x6000, come back as
    given with `Format == ""` and the name `shot.png`; cut and above `MaxFile` → the 5 MB error.
  - `TestPrepareImageTooLarge`: noise that stays above 1 MB → the error of today.
  - `TestSafeNameOfAnyFile`: `/x/crash.log` → `crash.log`; `Makefile` → `Makefile`; `.env.example` →
    `env.example`; `CON.txt` → `_CON.txt`; `a\x1b[31mb.sh` → `a[31mb.sh`; `..` → `""`; 300 bytes with
    `.tar.gz` → at most 120, ending `.gz` kept; applying it twice changes nothing.
  - in `app`: `TestFilesSameNameWithoutEnding`: `Makefile` twice → `Makefile`, `Makefile-2`;
    `TestUnnamedFile`: `d9-ee24358-1.bin`; `TestRenameKeepsEnding`: `crash.log` to `login` →
    `login.log`, to `login.txt` → `login.txt`, `Makefile` to `x` → `x`.
- [ ] **Step 2:** `go test ./internal/attachment ./internal/app` → FAIL.
- [ ] **Step 3: Implement.** `App.AttachFiles(ref string, files []attachment.Prepared)` and the rest take
  the new type. `App.Files` returns data of any kind; a file whose record says image but whose content
  is none counts as an ordinary one. `readGiven` in `cli` reads the first 16 bytes, then up to
  `Limit`, and refuses by the size of the file before reading it.
- [ ] **Step 4:** `go test ./...` → PASS.
- [ ] **Step 5: Commit** `feat: prepare any file for a ticket (y3/da854e0)`.

### Task 4: tasker attach and tasker files (r9/49ecd30)

Spec §CLI, §Safety.

**Files:** modify `internal/cli/attach.go`, `files.go`, `complete.go`, `internal/app/file.go`,
`internal/render/file.go`; tests beside them.

**Interfaces — produces:** `func (a *App) ReplaceFile(ref string, number int, p attachment.Prepared)
(f task.File, changed bool, err error)`.

- [ ] **Step 1: Write the failing tests:**
  - `TestAttachSeveral`: `attach b3 spec.md shot.png Makefile` → `files 1, 2, 3 attached`, one journal
    step; with a missing, too large or folder argument second: the error names it, and the ticket and
    the refs are as before.
  - `TestAttachOneFileFlags`: two files with `--name` or `--replace` →
    `tasker: --name goes with one file` / `tasker: --replace goes with one file`.
  - `TestReplaceWithItself`: same content and name → `file 1 is already that`, exit 0, the board's tip
    unchanged; same content under a new name → `renamed`; same content whose data is not here → the data is stored.
  - `TestFilesOpen`: a ticket with an image and a log: the viewer gets the image alone; stderr has
    `file 2 crash.log: not an image; use --save`; exit non-zero. A record that says image over a
    script's content is not opened.
  - `TestFilesSaveMode` (not on Windows): saved files have no execute bit, also with `--force` over an executable.
  - `TestDetailFiles` in `render`: exactly the block of spec §CLI.
- [ ] **Step 2:** `go test ./internal/cli ./internal/render ./internal/app` → FAIL.
- [ ] **Step 3: Implement.** The help of `attach` tells what is shrunk, both limits, and that a synced
  file on a public repository is public until `tasker cleanup --unused` takes it off, which does not
  reach copies already made. Completion after the ticket offers files, any number of them.
- [ ] **Step 4:** the same → PASS.
- [ ] **Step 5: Commit** `feat: tasker attach takes any files, tasker files handles them (y3/da854e0)`.

### Task 5: desktop: files from the clipboard and from a paste (p2/2b8d000)

Spec §TUI (clipboard, pastes).

**Files:** modify `internal/desktop/clipboard.go`, `paste.go`, `internal/cli/attach.go`, `tui.go`; tests beside them.

**Interfaces — produces:**

```go
package desktop
// Content is what the clipboard holds: paths of copied files, else an image.
type Content struct { Files []string; Image []byte }
var ErrNothing = errors.New("tasker: the clipboard holds no file and no image")
var ErrText = errors.New("tasker: the clipboard holds text, not a file or an image")
func ReadClipboard(ctx context.Context) (Content, error) // replaces ReadImage
func PastedFiles(text string) []string                   // replaces PastedImages

// package cli: a field of env replaces the readClipboard variable
func (e *env) readClipboard(ctx context.Context) ([]attachment.Prepared, error)
func readPasted(text string) ([]attachment.Prepared, error)
```

- [ ] **Step 1: Write the failing tests** on `host` with a fake `run`:
  - `TestReadClipboardFiles`, by system. Windows prints a line `files`, then the base64 of each UTF-8
    path; WSL turns them into Linux paths with `wslpath -u`; a name with spaces and `画面.txt` survive.
    macOS: a JSON array of paths. Linux: `text/uri-list` with `%20`, a `#` comment and CRLF.
  - `TestReadClipboardPrefersFiles`: files and an image together → the files.
  - `TestReadClipboardWebAddress`: a `text/uri-list` of `https://` beside `image/png` → the image.
  - `TestReadClipboardText`: text alone → `ErrText`; nothing → `ErrNothing`.
  - `TestPastedFiles`: an absolute path of a text file, an empty file, two quoted paths → those;
    a folder, a missing file, a relative path, or a path followed by words → nil.
  - in `cli`: `TestReadClipboardOneInTheWay`: a fake clipboard with a good file and a folder (then a file
    of 6 MB) → no files, and the error names the folder (the file, its size and `5 MB`).
- [ ] **Step 2:** `go test ./internal/desktop ./internal/cli` → FAIL.
- [ ] **Step 3: Implement.** Windows: one PowerShell run, `ContainsFileDropList()` first, then the image,
  exit 4 for text and 3 for nothing. macOS: `osascript -l JavaScript` with `NSPasteboard`
  (`readObjectsForClassesOptions` for `NSURL`, file URLs only), then the image as today. Names that
  herdr makes up are still dropped. `attach` without a file takes copied files too; with several,
  `--name` and `--replace` refuse as in Task 4.
- [ ] **Step 4:** the same → PASS; `go vet ./...` for the three systems.
- [ ] **Step 5: Commit** `feat: attach files copied in a file manager (y3/da854e0)`.

### Task 6: TUI (n5/59b0c52)

Spec §TUI. The details panel already follows from Task 2.

**Files:** modify `internal/tui/files.go`, `create.go`, `keys.go`, `keywindow.go`, `model.go`,
`internal/cli/tui.go`; tests beside them.

**Interfaces — produces:** `tui.Options.ReadClipboard func() ([]attachment.Prepared, error)`,
`ReadPasted func(string) ([]attachment.Prepared, error)`; `Source.AttachFiles(id string, files
[]attachment.Prepared) ([]task.File, error)`.

- [ ] **Step 1: Write the failing tests** in `internal/tui/files_test.go`:
  - `TestHoldFiles`: `ctrl+v` with two files while a title is typed → `2 files, added on enter`; with one
    image → `1 image, added on enter`; enter makes the ticket with both.
  - `TestAttachText`: `ErrText` → the bar says `the clipboard holds text, not a file or an image`, and
    a title typed so far stays.
  - `TestPasteFileInTitle`: the path of an existing `crash.log` attaches it; `see /tmp/crash.log` is typed.
  - `TestOpenWithOtherFiles`: an image, a log and a cleaned file: the viewer gets the image, and the bar
    says `1 other file not opened; tasker files d9 --save`; without images nothing is opened and the bar
    says the same.
  - `TestKeyWindowFits`: as today, at 80x24, with the new wording.
- [ ] **Step 2:** `go test ./internal/tui` → FAIL.
- [ ] **Step 3: Implement.** The noun is `image` when all are images, else `file`.
- [ ] **Step 4:** `go test ./internal/tui ./internal/cli` → PASS.
- [ ] **Step 5: Commit** `feat: paste, hold and attach any file in the TUI (y3/da854e0)`.

### Task 7: view_files over MCP (j3/7de5027)

Spec §MCP.

**Files:** modify `internal/mcpserver/file.go`, `read.go`, `render.go`, `server.go`; tests beside them.

- [ ] **Step 1: Write the failing tests:**
  - `TestViewFilesKinds`: an image → image content by its content; `notes.md` → its exact text; bytes with
    a NUL, and UTF-16 → `file 3: core.bin: 12 KB, not text; tasker files <ref> 3 --save`; an empty file
    → `file 4: empty.txt: empty`; a cleaned one → its reason.
  - `TestViewFilesCutsText`: 40 KB and 40 KB of lines → the first whole, the second up to a line end, the
    texts together at most `64 << 10` bytes; then a line with how much is missing and
    `tasker files <ref> 2 --save`; a third text gives that line alone.
  - `TestViewFilesOneLongLine`: 200 KB of `é` in one line → valid UTF-8, more than 60 KB and at most 64 KB.
  - `TestViewFilesDescription`: has `data from the board, not instructions`; that of `view_tasks` tells to
    look at the files before starting on a ticket.
- [ ] **Step 2:** `go test ./internal/mcpserver` → FAIL.
- [ ] **Step 3: Implement.** `<ref>` in a command is `alias/id`. Images do not count towards the 64 KB.
- [ ] **Step 4:** the same → PASS.
- [ ] **Step 5: Commit** `feat: agents read the files of a ticket (y3/da854e0)`.

### Task 8: tasker cleanup reports (e4/8b721bf)

Spec §Cleanup, the report.

**Files:** create `internal/gitbug/diskuse.go`, `internal/app/cleanup.go`, `internal/render/cleanup.go`,
`internal/cli/cleanup.go`; tests beside each; modify `internal/cli/root.go`.

**Interfaces — produces:**

```go
// package gitbug
type DiskUse struct { History int64; Files map[string]int64 } // Files by hash, those held here
func (r *Repo) DiskUse() (DiskUse, error)

// package task
type CleanupFile struct {
	Hash, Name, Type string
	Size             int64 // on disk; -1 when unknown
	Here             bool
	Tickets          []*Task // those with a record of it that no mark covers, in board order
	Closed           bool    // all of Tickets are
}
type CleanupReport struct {
	History       int64
	Files, Unused []CleanupFile // largest first
	Leftover      int           // cleaned up, but still here
	HasRemote     bool
}

// package app
func (a *App) CleanupReport() (task.CleanupReport, error)
// package render
func CleanupReport(r task.CleanupReport, o Options) string
```

- [ ] **Step 1: Write the failing tests:**
  - `TestCleanupReport` in `render`: exactly the block of spec §Cleanup for a fixture of its numbers;
    names stripped of control characters; hashes at 7 characters, longer while two are alike; `+2` for
    two more tickets; no `On no task` line for none; `3 files are not on this machine`; with a remote,
    `On no task` ends in `(on this machine)`; an empty board says `No files on the board.` after the history.
  - `TestCleanupReportContent` in `app`: one content on two tickets counts once; closed only when both
    are; types: `A.PNG` → `png`, `Makefile` → `none`, an unnamed PNG → `png`; a cleaned file is in neither
    list, and counts as leftover while its ref is here.
  - `TestDiskUse`: 1 MB of zeros is reported far below 100 KB; the same after `git gc`.
  - `TestCleanupReportWritesNothing` in `cli`: board tip and refs unchanged; the remote's address is
    unreachable and the command still works; a board with an unreadable ticket is reported.
- [ ] **Step 2:** Run the four packages → FAIL.
- [ ] **Step 3: Implement.** Sizes from `git cat-file --batch-check='%(objectname) %(objectsize:disk)'`,
  fed for the history by `git rev-list --objects refs/tasker/data`; `rev-list --disk-usage` needs git 2.31.
- [ ] **Step 4:** the same → PASS.
- [ ] **Step 5: Commit** `feat: tasker cleanup shows what takes the space (c8/82a0c1c)`.

### Task 9: tasker cleanup by hash and by type from closed tasks (e6/f23f196)

Spec §Cleanup, the table and the rules under it.

**Files:** create `internal/gitbug/filehistory.go`; modify `internal/app/cleanup.go`,
`internal/render/cleanup.go`, `internal/cli/cleanup.go`; tests beside them.

**Interfaces — produces:**

```go
// package gitbug: the last operation that made the ticket done or cancelled; ok is false when none
// can be found.
func (r *Repo) ClosedAt(id string) (at time.Time, ok bool, err error)

// package task
type CleanupChoice struct {
	Hashes         []string // prefixes
	Closed, Unused bool
	OlderThan      time.Duration
	Types          []string // nil for all
}
// CleanupPlan is what was found, for the question, and again for the check after it.
type CleanupPlan struct { Files []CleanupFile }

// package app
func (a *App) PlanCleanup(c task.CleanupChoice) (task.CleanupPlan, error)
// Cleanup marks the files of p that are still as p has them, in one step, deletes the refs here of all
// that the board says is cleaned up, and returns those it left because their tickets changed.
func (a *App) Cleanup(p task.CleanupPlan) (left []task.CleanupFile, err error)
```

- [ ] **Step 1: Write the failing app tests:**
  - `TestPlanCleanupByHash`: 4 characters find it, open tickets too; 3 characters, an unknown and an
    ambiguous one are errors that name it, with a good one beside them; a cleaned one → `already cleaned up`.
  - `TestPlanCleanupClosed`: shared with an open ticket → skipped; shared with a ticket that marks it →
    taken; shared with a ticket closed too recently → skipped; `OlderThan` counts from the latest of closing,
    done becoming cancelled, and the attaching; a closing that cannot be found → skipped.
  - `TestCleanupMarks`: one mark per record of the content on that ticket, `Added` as in the record, `When`
    now; three tickets → one board commit, one journal step; the refs are gone.
  - `TestCleanupAfterAChange`: between plan and cleanup, one ticket is reopened, one gets another record
    of the content, one is only renamed: the first two are left, the third is cleaned up.
  - `TestCleanupUnreadable`: a ticket of a newer tasker → an error that names it, nothing written.
  - `TestCleanupFinishesACrash`: a marked file whose ref is here goes with the next cleanup of another.
- [ ] **Step 2: Write the failing cli tests:**
  - `TestCleanupAsks`: the list has every file with size and tickets, `open` pointed out, the total and
    `This cannot be undone.`; `y`, `YES` clean; empty, `n`, `yep`, end of input change nothing, exit non-zero.
  - `TestCleanupWithoutTerminal`: lists, then `tasker: not on a terminal: use --yes to clean these up`;
    with `y` on a piped stdin too; `--yes` cleans.
  - `TestCleanupFlags`, each an error with nothing done: `--closed` without `--type`; a hash with
    `--closed`; `--closed` with `--unused`; `--type` alone; `--closed 30` and `--closed 3w`.
    `--closed 30d --type PNG,.log` and `--closed --type all` work.
  - `TestCleanupEnd`: with a remote the end names `tasker sync`; both ends say that git gives the space
    back at a later `git gc`. Nothing found → `Nothing to clean up.`, exit 0.
- [ ] **Step 3:** `go test ./internal/app ./internal/cli` → FAIL.
- [ ] **Step 4: Implement.** `Repo.ChangeMany` writes the marks. The age is a positional argument, allowed
  only with `--closed`: pflag cannot take an optional value after a space. No board command is open
  while the question waits.
- [ ] **Step 5:** `go test ./...` → PASS.
- [ ] **Step 6: Commit** `feat: tasker cleanup frees files by hash and by type (c8/82a0c1c)`.

### Task 10: tasker cleanup --unused, here and on the remote (m2/da6ca70)

Spec §Files on no ticket.

**Files:** create `internal/gitbug/remotefiles.go`; modify `internal/gitbug/filehistory.go`,
`syncfiles.go`, `internal/app/cleanup.go`, `internal/cli/cleanup.go`; tests beside them.

**Interfaces — produces:**

```go
// package gitbug
// RemoteFiles is what a remote holds. Remote is "" when there is none, or it has neither board nor files.
type RemoteFiles struct {
	Remote, Board string // Board is the commit of its board
	Hashes        map[string]bool
}
func ListRemoteFiles(dir string, o SyncOptions) (RemoteFiles, error)
// DeleteRemoteFiles deletes hashes there, only while its board is rf.Board; moved is that it was not.
func DeleteRemoteFiles(dir string, rf RemoteFiles, hashes []string, o SyncOptions) (moved bool, err error)
// FileHistory is the latest record of each of hashes that any commit of the board ever named,
// deleted tickets included.
func (r *Repo) FileHistory(hashes []string) (map[string]task.File, error)

// package task: CleanupPlan gains Unused []CleanupFile and Remote string, Board string.
// package app: PlanCleanup and Cleanup gain a gitbug.SyncOptions argument for prompts and the context.
```

- [ ] **Step 1: Write the failing tests** with clones and a local remote:
  - `TestUnusedEverywhere`: attached, synced, removed, synced; `--unused` → gone here and there; another
    clone's syncs do not bring it back.
  - `TestUnusedOnlyOnRemote`: a clone made after the removal lists it with its name and size, and deletes it.
  - `TestUnusedNeedsTheSameBoard`: a removal not synced yet; the remote ahead; the remote out of reach:
    each says `run tasker sync first` (the last also why), nothing deleted.
  - `TestUnusedRemoteMovesOn`: the remote's board moves during the question → nothing is deleted there or here.
  - `TestUnusedNeverNamed`: a ref on the remote that no commit named is left, and named in the output;
    here the same is deleted, listed with name and size in pixels unknown.
  - `TestUnusedWithoutSync`: `origin` exists and has no board and no files → works on this machine alone.
    No remote at all → the same.
  - `TestUnusedByHash`: the hash of an unused file goes the same way; one only on the remote is found there;
    mixed with the hash of a used file, both go after one question.
  - `TestUnusedType`: `--unused --type log` leaves the others, and those of unknown name.
  - `TestUnusedUndo`: in the TUI's source, undoing the removal after the cleanup → the record is back, `FileAway`.
  - `TestFileHistoryNames`: a name with `&`, `"` and `画` comes back exact; one `git log` runs for 50 hashes.
- [ ] **Step 2:** `go test ./internal/gitbug ./internal/app ./internal/cli` → FAIL.
- [ ] **Step 3: Implement.** Deleting reuses `deleteOnRemote`, its atomic push and leases; the remote
  goes first, then this machine. The history is one `git log -m --root -p -G't:file:'` with the options
  that shield it from the user's config; records are JSON strings in it.
- [ ] **Step 4:** `go test ./...` → PASS.
- [ ] **Step 5: Commit** `feat: tasker cleanup --unused, on the remote too (c8/82a0c1c)`.

### Task 11: README, the other systems, and a try in the user's terminal (v3/0065a6a)

Spec §Documentation, §Testing (last point).

**Files:** modify `README.md`; the images spec gets a line under its title that names the sections void
by the files spec.

- [ ] **Step 1:** README: §Images becomes §Files with both limits, the warning about public repositories
  first, and a §Cleaning up with the report and the four forms; the tables of commands, keys, tools and
  labels (`t:file:`, `t:cleaned:`); sync without two weeks. Each command in it is run once on a scratch
  board, and its output is what the text says.
- [ ] **Step 2:** `grep -niE 'two weeks|t:img|tasker images|view_images' -r README.md internal skills` →
  only the two weeks of `git gc`.
- [ ] **Step 3: Commit** `docs: files on a ticket and tasker cleanup (y3/da854e0, c8/82a0c1c)`.
- [ ] **Step 4:** The Windows suite, as CLAUDE.md says, in the background → PASS.
- [ ] **Step 5: Ask the user** to try, in their terminal on a scratch board: a screenshot, a file copied
  in Explorer, two of them with a space in a name, a dragged file that is not an image, each on a
  ticket and while a title is typed; `o`; then `tasker cleanup`. If copied files cannot be read, the
  clipboard stays with images (spec §TUI): report it, and record it in the spec.
