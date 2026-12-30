# Images on a ticket Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A screenshot goes from the clipboard onto a ticket in one key press, syncs, can be
opened, exported and seen by an agent, and gives its space back after the ticket is closed.

**Architecture:** An image is a git blob held by `refs/tasker/images/<hash>`; the ticket names
it in a reserved `t:img:` label. Three leaf packages know nothing of the board: `picture`
(formats, shrinking, names) and `desktop` (clipboard, viewer, pasted paths), and the record
model in `task`. `gitbug` stores blobs and tells live from dead by the board's history, `app`
ties them together, and the CLI, TUI and MCP server are thin over `app`.

**Tech Stack:** Go, stdlib `image/*` codecs, git-bug v0.12.0, cobra, bubbletea v2, MCP go-sdk
v1.9.1. No new module.

**Spec:** `docs/superpowers/specs/2026-12-30-attach-images-design.md`. Read it whole before any
task: tasks name its sections and do not repeat them.

## Global Constraints

- Go only, `CGO_ENABLED=0`, Linux, macOS and Windows.
- Image data is never reachable from the board's history; git-bug's `files` are not used.
- Image refs are `refs/tasker/images/<blob hash>` and point at the blob, never at a commit. Only
  refs whose name is the hash they point at, and which point at a blob, are ever touched or used.
- Record: `t:img:<number>:<blob hash>:<width>x<height>:<bytes>:<added, unix time>:<escaped name>`.
- Limits: 256 colours, 1 MB (`1 << 20` bytes) stored, 50 megapixels, live for 14 days (`14*24h`).
  None is a setting.
- An image problem never fails a board sync, and never breaks reading a ticket.
- Only `internal/gitbug` imports git-bug and go-git. `internal/tui` does not import
  `internal/app` (`isolation_test.go`), so types they share live in `task`, `picture` or `render`.
- Text from a board is filtered with `render.StripControl` before it is printed.
- New tests call `t.Parallel()`, except those that use a `*ForTest` hook, a seam or env. A new
  package whose tests make repositories gets a `TestMain` calling `testrepo.Main`.
- Never run `tasker done`. Nothing is pushed to `origin` while executing; tests use local remotes.
- Commit messages end with `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`.

## Review Focus

- A ticket this tasker cannot read (written by a newer one) may name an image: nothing is
  deleted that it could still need. (Task 4)
- One picture on two tickets: closing or removing it from one keeps it for the other. (Task 4)
- A picture attached again while its old ref is due for deletion: it is there after the attach
  and after the next sync. (Task 5)
- Pictures that shrinking would spoil: transparent PNGs stay transparent, an animated GIF keeps
  moving, a phone's JPEG does not turn on its side. (Task 2)
- The task under the cursor is deleted, or the cursor moves, while the clipboard is read: the
  image goes to the task it was meant for, or the bar says why not. (Task 9)

---

### Task 1: desktop: the clipboard image, and a try in the user's terminal (w2/a6b6e6b)

First because the feature rests on it (spec §Constraints and checks). Spec §Clipboard.

**Files:**
- Create: `internal/desktop/clipboard.go`, `internal/desktop/wsl.go`
- Test: `internal/desktop/clipboard_test.go`

**Interfaces — produces:**

```go
var ErrNoImage = errors.New("tasker: the clipboard holds no image")

// NoClipboardError: there is no way to read the clipboard here. Hint names the
// tool to install, or says to attach a file.
type NoClipboardError struct{ Hint string }

func ReadImage(ctx context.Context) ([]byte, error) // the image's bytes, PNG where the system converts
func isWSL() bool                                   // /proc/sys/kernel/osrelease contains "microsoft", any case

// host is what ReadImage depends on, so that every system is tested on any.
type host struct {
	goos     string
	wsl      bool
	getenv   func(string) string
	lookPath func(string) (string, error)
	run      func(ctx context.Context, argv ...string) (stdout []byte, exit int, err error)
}
func (h host) readImage(ctx context.Context) ([]byte, error)
```

- [ ] **Step 1: Write the failing tests** on `host.readImage` with a fake `run`:
  - `TestReadImageWindows`: argv has `-NoProfile`, `-NonInteractive`, `-STA`; base64 on stdout
    decodes to the bytes; exit 3 gives `ErrNoImage`.
  - `TestReadImageWSLFallsBackToTheFullPath`: `lookPath("powershell.exe")` fails, and the command
    run is `/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe`.
  - `TestReadImageMac`: stdout `«data PNGf89504E47»` decodes to `\x89PNG`; a non-zero exit gives
    `ErrNoImage`.
  - `TestReadImageLinux`: with `WAYLAND_DISPLAY` set runs `wl-paste --no-newline --type image/png`;
    with only `DISPLAY`, `xclip -selection clipboard -t image/png -o`. The types are listed first
    (`wl-paste --list-types`, `xclip … -t TARGETS -o`): no `image/png` among them gives `ErrNoImage`.
  - `TestReadImageNoWay`: Wayland without the tool gives a `*NoClipboardError` whose hint holds
    `wl-clipboard`; X11, `xclip`; neither display set, `attach a file`.
- [ ] **Step 2:** `go test ./internal/desktop` → FAIL, undefined names.
- [ ] **Step 3: Implement.** The PowerShell script loads `System.Windows.Forms` and
  `System.Drawing`, does `exit 3` when `ContainsImage()` is false, else saves `GetImage()` as PNG
  to a memory stream and writes it as base64. macOS: `osascript -e 'the clipboard as «class PNGf»'`.
- [ ] **Step 4:** `go test ./internal/desktop` → PASS.
- [ ] **Step 5: Try it with the user.** Write a throwaway Bubble Tea program in the scratchpad, not
  in the repository, that sets the keyboard modes as `tui.Model.View` does, prints the name of each
  key and the content of each paste, and on `ctrl+v` or `alt+v` prints the size of what `ReadImage`
  returns and the time taken. Ask the user to copy a real screenshot, run it with `! <command>`,
  press both keys, and drag an image file in. Record what came through in the spec's §Constraints
  and checks. **If neither key arrives, or the image cannot be read, stop and tell the user.**
- [ ] **Step 6: Commit** `feat: read the clipboard image`, the spec edit included.

### Task 2: picture: formats, shrinking and names (v1/ef89f60)

Spec §Shrinking, §Names, §Safety.

**Files:**
- Create: `internal/picture/picture.go`, `internal/picture/shrink.go`, `internal/picture/name.go`
- Test: `internal/picture/picture_test.go`, `internal/picture/shrink_test.go`, `internal/picture/name_test.go`

**Interfaces — produces:**

```go
type Format string // "png", "jpeg", "gif"
func (f Format) Ending() string // ".png", ".jpg", ".gif"
func (f Format) MIME() string   // "image/png", ...

func Sniff(data []byte) (Format, bool) // by content

const MaxStored, MaxPixels = 1 << 20, 50_000_000

// Prepared is an image ready to store.
type Prepared struct {
	Data          []byte
	Format        Format
	Width, Height int
	Name          string // safe, with the format's ending; "" for none
}

func Prepare(data []byte, name string, original bool) (Prepared, error)
func SafeName(name string, f Format) string // "" when nothing usable is left
func Size(bytes int) string                 // "83 KB", "1.2 MB"; 1024 to the KB, at least "1 KB"
```

- [ ] **Step 1: Write the failing tests:**
  - `TestPrepareShrinks`: a drawn 400x300 image with more than 256 colours comes out as `png`,
    400x300, decoding to `*image.Paletted` with `len(Palette) <= 256`.
  - `TestPrepareKeepsFewColoursExact`: at most 256 colours in, every pixel equal out.
  - `TestPrepareKeepsTheSmaller`: an already smaller file comes back byte for byte.
  - `TestPrepareOriginal`: `original` returns the bytes given, a JPEG as `jpeg`.
  - `TestPrepareRefuses`: text → an error naming `PNG, JPEG or GIF`; noise above the limit → the
    size and `1 MB`, with `original` too; a PNG whose header claims 10000x6000 → `50 megapixels`,
    from `image.DecodeConfig` alone (the file has no pixel data).
  - `TestPrepareKeepsTransparency`: a pixel of alpha 0 and one of alpha 128 in a many-coloured PNG
    come back with alpha 0 and within 8 of 128.
  - `TestPrepareLeavesGIFsAlone`: a two-frame GIF comes back byte for byte.
  - `TestPrepareLeavesRotatedJPEGsAlone`: a JPEG with EXIF orientation 6 comes back byte for byte.
  - `TestSafeName`, a table: `/tmp/a/shot.jpg` as png → `shot.png`; `C:\x\shot.png` → `shot.png`;
    `../../.bashrc` → `bashrc.png`; `a\x1b[31mb.png` → `a[31mb.png`; `CON.png` → `_CON.png`;
    `a<b>:c?.png` → `a_b__c_.png`; `"  "`, `.` and `..` → `""`; a 300-byte name is cut to at most
    120 bytes at a rune boundary, ending kept; `v1.2` → `v1.2.png`; `shot.PNG` as png → `shot.PNG`.
  - `TestSafeNameIsStable`: `SafeName(SafeName(x)) == SafeName(x)` for each row.
- [ ] **Step 2:** `go test ./internal/picture` → FAIL.
- [ ] **Step 3: Implement.** Colours: exact when there are at most 256, else median cut over a
  histogram of 5 bits a channel, alpha included, then the nearest palette colour for each histogram
  cell; no dithering. PNG at `png.BestCompression`. A GIF is always stored as given: it has at most
  256 colours already and may be animated. A name keeps its ending when that names the format in any
  case (`.jpeg` too); another known image ending is replaced; anything else gets the ending added.
- [ ] **Step 4:** `go test ./internal/picture` → PASS.
- [ ] **Step 5: Compare by eye.** Shrink the screenshots used for the spec's measurements (git-bug's
  `doc/assets/web-screenshot-*.png`, pprof's `doc/images/webui/*.png` in the module cache) and any
  the user gave in Task 1 into the scratchpad, look at each pair, and tell the user the paths and
  sizes. Small coloured accents and text edges must survive. Fix the picking of colours if not, and
  record the outcome in the spec's §Shrinking.
- [ ] **Step 6: Commit** `feat: shrink and name images`.

### Task 3: task: the image records of a ticket (w1/d7a7431)

Spec §Storage, §Numbers.

**Files:**
- Create: `internal/task/image.go`
- Modify: `internal/task/labels.go` (`Meta`, `ParseLabels`), `internal/task/task.go` (`Task`), `internal/task/board.go`
- Test: `internal/task/image_test.go`

**Interfaces — produces:**

```go
const ImagePrefix = "t:img:"

type Image struct {
	Number, Width, Height, Bytes int
	Hash                         string
	Added                        time.Time
	Name                         string // as stored; picture.SafeName before any use as a file name
}
func (i Image) Label() string
func ParseImage(label string) (Image, bool)

type ImageState int // of an image a ticket names
const ( ImageHere ImageState = iota; ImageAway; ImageRemoved )

type ImageLife int // of an image ref
const ( ImageUnknown ImageLife = iota; ImageLive; ImageDead )
const ImageKept = 14 * 24 * time.Hour

type ImageFile struct { Image Image; Name string; Data []byte } // Name is safe and unique in its list
type MissingImage struct { Image Image; State ImageState }

// Meta.Images: the records that parse, in label order. Task.Images: sorted by number.
func (t *Task) ImageNumbered(n int) (Image, bool)
```

- [ ] **Step 1: Write the failing tests:**
  - `TestImageLabelRoundTrips`: names `""`, `a b:c.png`, `ünï.png` and `100%.png` survive, and the
    label has no space; one literal label is asserted whole:
    `t:img:2:<40 hex>:1760x1067:84992:1798639200:login%20overlap.png`.
  - `TestParseImageRefuses`: number 0, a hash that is not 40 or 64 lower-case hex, a negative size,
    a missing part, a bad escape.
  - `TestParseLabelsKeepsEveryImage`: two records both count, a broken one is dropped, and none
    shows in `Meta.Labels`.
  - `TestDuplicateImageNumbers`: number 1 twice: the earlier `Added` keeps it, a tie goes to the
    lower hash; the other gets the highest number the ticket holds + 1; one `Repair` has the old
    label in `Remove` and the new one in `Add`; the same labels in another order give the same board.
- [ ] **Step 2:** `go test ./internal/task` → FAIL. **Step 3: Implement**; the name is escaped with
  `url.PathEscape` plus `:` as `%3A`. **Step 4:** `go test ./internal/task` → PASS.
- [ ] **Step 5: Commit** `feat: image records on a ticket`.

### Task 4: gitbug: image blobs, and which are live (w1/d7a7431, g8/ed8ffd4)

Spec §Storage, §Freeing the space.

**Files:**
- Create: `internal/gitbug/image.go`, `internal/gitbug/imagelife.go`
- Test: `internal/gitbug/image_test.go`, `internal/gitbug/imagelife_test.go`

**Interfaces — produces:**

```go
func (r *Repo) StoreImage(data []byte) (hash string, err error)     // the blob, then its ref; again is no error
func (r *Repo) HoldImage(hash string) error                         // the ref alone, for a blob that is here
func (r *Repo) ReadImageData(hash string) ([]byte, error)
func (r *Repo) ImageRefs() (map[string]bool, error)                 // hashes held here
func (r *Repo) DropImages(hashes []string) error
func (r *Repo) LabelsEver(id, prefix string) ([]string, error)      // every such label the task's history ever added
func (r *Repo) ImageLives(hashes []string, now time.Time) (map[string]task.ImageLife, error)
func (r *Repo) HasRemote() (bool, error)

func imageRefs(gitDir string) (map[string]bool, error)              // for sync, which has no Repo
func dropImageRefs(gitDir string, hashes []string) error
```

- [ ] **Step 1: Write the failing tests.** `now` is passed in, so ages need no clock seam.
  - `TestStoreImage`: the ref points at the blob (`git cat-file -t` is `blob`), storing twice is
    fine, `git log --all --format=%H` is the same before and after, the data reads back, and the
    board opens and lists its tasks as before.
  - `TestImageRefsSkipsStrangers`: `refs/tasker/images/probe`, a hash-named ref at another blob and
    one at a commit are not listed.
  - `TestLabelsEver`: a label added and removed is still listed.
  - `TestImageLives`, each at +13 and +15 days: on an open task → live, live; closed → live, dead;
    closed then reopened → live, live; label removed → live, dead; attached to a closed task → live,
    dead counted from the attach; task deleted from the board → live, dead.
  - `TestImageOnTwoTasksLives`: closed on one, open on the other → live at +15 days.
  - `TestImageNoBoardNamed` → `ImageUnknown`.
  - `TestImageLivesWithAnUnreadableTask` (`testrepo.MakeNewer`): what would be dead is
    `ImageUnknown` while the board has any task this tasker cannot read.
- [ ] **Step 2:** `go test ./internal/gitbug -run 'Image|LabelsEver'` → FAIL.
- [ ] **Step 3: Implement.** Refs go through `gitExit` (`update-ref`, `update-ref --stdin` for
  many, `for-each-ref` with name, object and type). A hash is live when a task that is not closed
  names it. Otherwise its last use is the later of:
  - the committer time of the newest commit of
    `git log -m -1 --format=%ct -S<hash> refs/tasker/data`, which is the last command that added or
    removed its label, or removed the task holding it;
  - for each closed task that names it, the time its replayed history last went from open to closed
    (`journalReader.task`, `states`).

  No commit found → `ImageUnknown`. (`-S` over this repository's 1,385 board commits takes 0.16 s.)
- [ ] **Step 4:** the same run → PASS. **Step 5: Commit** `feat: store images beside the board`.

### Task 5: app: attach, replace, rename, remove, read (w1/d7a7431, g8/ed8ffd4)

Spec §Numbers, §Names, §Freeing the space (no remote), §CLI (file names).

**Files:**
- Create: `internal/app/image.go`
- Modify: `internal/app/app.go` (`Reload` forgets the states)
- Test: `internal/app/image_test.go`

**Interfaces:**
- Consumes: Tasks 2–4.
- Produces, on `*App`; writes follow `SetLabels` (`internal/app/label.go`): heal, resolve, write, reload:

```go
func (a *App) AttachImages(ref string, imgs []picture.Prepared) ([]task.Image, error)
func (a *App) ReplaceImage(ref string, number int, img picture.Prepared) (task.Image, error)
func (a *App) RenameImage(ref string, number int, name string) (changed bool, err error)
func (a *App) RemoveImages(ref string, numbers []int) ([]task.Image, error)

// ImageFiles is the data and file name of the images given, all without
// numbers, and those that are not here.
func (a *App) ImageFiles(ref string, numbers []int) ([]task.ImageFile, []task.MissingImage, error)
func (a *App) ImageState(img task.Image) task.ImageState // remembered until Reload or RefreshImages
func (a *App) RefreshImages()

type NoImageError struct { Ref string; Number int } // "tasker: d9/ee24358 has no image 4"
```

- [ ] **Step 1: Write the failing tests:**
  - `TestAttachNumbers`: attach two, remove 2, attach → 1 and 3; removing 3 and attaching gives 4.
  - `TestAttachSeveralIsOneWrite`: two images in one call make one operation (`testrepo.WriteCount`).
  - `TestReplaceKeepsNumberAndName`: same number, new hash, old name; with `img.Name` set, that name;
    a stored `shot.png` replaced by an unnamed JPEG original becomes `shot.jpg`.
  - `TestRenameImage`: `../x` is stored as `x.png`; the same name again → `false`; a name with
    nothing usable is refused.
  - `TestRemoveImagesChecksFirst`: `[1, 9]` → `*NoImageError` for 9, and 1 is still there.
  - `TestImageFilesNames`: `shot.png` twice → `shot.png`, `shot-2.png` (compared without case);
    unnamed → `<alias>-<7 of id>-<n>.png`; without an alias, `<7 of id>-<n>.png`; the ending follows
    the content, whatever the record says.
  - `TestImageState`: ref dropped on an open task → `ImageAway`; closed 15 days → `ImageRemoved`
    (seam `imageNow`, serial).
  - `TestAttachAgainKeepsTheImage`: a picture dead for a day and attached again to an open task is
    held after the attach, also when its ref is dropped between the store and the label write
    (a `*ForTest` hook, serial).
  - `TestAttachCleansWithoutARemote`: a dead image's ref goes on the next attach; with a remote
    configured it stays.
- [ ] **Step 2:** `go test ./internal/app -run Image\|Attach` → FAIL.
- [ ] **Step 3: Implement.** Order in a write: `StoreImage`, label, `HoldImage`. A new number is the
  highest in `LabelsEver(id, task.ImagePrefix)` + 1. A failed cleanup is ignored: the next attach
  tries again.
- [ ] **Step 4:** the same run → PASS. **Step 5: Commit** `feat: attach images to a task`.

### Task 6: journal and undo know images (z9/d777731)

Spec §CLI (journal), §TUI (`u`, `U`), §Freeing the space (undone tickets).

**Files:**
- Modify: `internal/task/journal.go`, `internal/gitbug/journal.go` (`net`), `internal/render/journal.go`
  (`journalWhat`), `internal/app/revert.go` (`planFields`), `internal/app/revert_new.go` (`look`)
- Test: `internal/gitbug/journal_test.go`, `internal/render/journal_test.go`, `internal/app/revert_test.go`

**Interfaces — produces:** `TaskChange.ImagesAdded, ImagesRemoved []string`: `t:img:` labels, sorted;
`Empty()` counts them. `JournalState` is unchanged (it is compared with `==`).

- [ ] **Step 1: Write the failing tests:**
  - `TestJournalImages`: `image 1 added`, `image 1 removed`; number 1 on both sides with another
    hash → `image 1 replaced`; same hash, other name → `image 1 renamed`; ordered by number.
  - `TestRevertImages`: attach, revert → no image; revert the revert → the same label back. The same
    for replace, rename and remove.
  - `TestRevertImageChangedSince`: attach, rename, revert the attach → left alone, `task.LeftChanged`.
  - `TestRevertCreateWithImage`: `Create` and `AttachImages` in one `Command`: revert removes the
    task, redo brings it back with its image; when another image was attached in between, the task
    counts as changed since.
- [ ] **Step 2:** `go test ./internal/render ./internal/gitbug ./internal/app -run 'Journal|Revert'` → FAIL.
- [ ] **Step 3: Implement.** In `planFields`, a label in `ImagesAdded` that is no longer held leaves
  the images of that task alone; `stillAsPlanned` needs no change, it compares raw labels.
- [ ] **Step 4:** the same run → PASS. **Step 5: Commit** `feat: images in the journal and in undo`.

### Task 7: sync sends, fetches and cleans up images (g8/ed8ffd4, f4/9f7dc5e)

Spec §Sync, §Freeing the space.

**Files:**
- Create: `internal/gitbug/syncimages.go`
- Modify: `internal/gitbug/sync.go` (`SyncOptions`, `SyncResult`, `add`, `send`, the end of `rounds`),
  `internal/app/sync.go`, `internal/cli/sync.go` (`syncLines`, `syncStatusText`)
- Test: `internal/app/syncimages_test.go`, `internal/cli/sync_internal_test.go`

**Interfaces — produces:**

```go
// SyncOptions
ImageLives func(hashes []string) (map[string]task.ImageLife, error) // nil skips the image steps
// SyncResult
ImagesSent, ImagesReceived int
```

`app.Sync` sets `ImageLives` when nil, opening the board for each call as `healBoard` does.

- [ ] **Step 1: Write the failing tests**, on two clones and a local bare remote:
  - `TestSyncCarriesImages`: attach in A, sync A, sync B → B reads the same bytes; counts 1 sent,
    1 received; a second sync of each moves none.
  - `TestSyncSendsImagesBeforeTheBoard`: with a `pre-receive` hook in the remote that logs refs, the
    image ref comes in an earlier push than `refs/tasker/data`.
  - `TestSyncImagesOnEqualBoards`: B lost its image ref; sync with nothing else to do fetches it.
  - `TestSyncDeletesDeadImages`: closed 15 days (seam) → the ref is gone on the remote and in A;
    then in B at its next sync; B, holding an old ref, does not send it back.
  - `TestSyncLeavesUnknownImages`: a remote image ref no board commit names is not deleted or fetched.
  - `TestSyncImageFailureIsAWarning`: a remote whose `update` hook refuses `refs/tasker/images/*`:
    the board is sent, `err` is nil, and one warning starts with `images: `.
  - `TestSyncOldTaskerBoard`: a remote with no image refs gives no warning and no new output.
  - `TestSyncTextImages`: `Synced with origin: sent 1 task, sent 2 images, received 1 image.`; images
    alone → `Synced with origin: sent 1 image.`; none → the text of today.
- [ ] **Step 2:** `go test ./internal/app ./internal/cli -run Sync` → FAIL.
- [ ] **Step 3: Implement.** `git ls-remote <remote> 'refs/tasker/images/*'` at most once before a
  send and once at the end; a line counts only when the ref's name is its hash. In `send`, before
  the push: push the live ones held here that the remote lacks. After the last round: the same push
  if no `send` ran, then fetch live ones by exact refspec with the flags `round` uses, then delete
  the dead on the remote, then here. `ImageLives` is called only with a non-empty list. At most 100
  refspecs a git command. After a fetch, a ref that is not at a blob is dropped. Each step's failure
  becomes a warning and the next step still runs; a cancelled context ends the sync with
  `ErrSyncInterrupted`.
- [ ] **Step 4:** the same run → PASS, and `go test ./internal/gitbug` → PASS.
- [ ] **Step 5: Commit** `feat: sync images`.

### Task 8: CLI: attach, images, and the Images section (u0/abceb00)

Spec §CLI, §Safety.

**Files:**
- Create: `internal/render/image.go`, `internal/desktop/open.go`, `internal/cli/attach.go`, `internal/cli/images.go`
- Modify: `internal/render/list.go` (`Options`), `internal/render/view.go` (`Detail`), `internal/cli/view.go`,
  `internal/cli/root.go`, `internal/cli/complete.go`
- Test: `internal/render/image_test.go`, `internal/desktop/open_test.go`, `internal/cli/attach_test.go`,
  `internal/cli/images_test.go`, `internal/cli/complete_test.go`

**Interfaces — produces:**

```go
// render
Options.ImageState func(task.Image) task.ImageState // nil: all are here
func ImageLines(imgs []task.Image, state func(task.Image) task.ImageState) []string // aligned, no indent
func MissingReason(s task.ImageState) string // "removed", or "not on this machine; tasker sync gets it if the remote still has it"

// desktop
func OpenFiles(files []task.ImageFile) error // writes them to the user's cache folder, starts the viewer, does not wait
```

- [ ] **Step 1: Write the failing tests:**
  - `TestDetailImages`: the spec's `Images:` block, character for character, between `Labels:` and
    `Subtasks:`; no section without images; a name holding `\x1b` is printed without it.
  - `TestAttachFile`, `TestAttachClipboard` (seam `readClipboard`), and each flag: `--name`,
    `--original`, `--replace 1` (keeps the name `shot.png` though the new file is `new.png`),
    `--replace 1 --name x.png`. Output is the task's headline with `image 1 attached` or
    `image 1 replaced`, and the board commit's subject is `tasker: attach <alias/id>`.
  - `TestImagesSave`: the spec's three examples as typed, with `~` already expanded by the shell;
    `--save=dir`; `--save dir 2`; a missing folder with a trailing slash is made; two arguments that
    are not numbers are refused; several images with a file name are refused.
  - `TestImagesSaveRefusesToOverwrite`: one of two files exists → nothing written, the file named,
    non-zero exit; `--force` overwrites.
  - `TestImagesSaveStaysInTheFolder`: a record written straight to the board with the name
    `../../evil.png` lands inside the folder as `evil.png`.
  - `TestImagesMissing`: one here, one away: the first is saved, stderr names the second with its
    reason, non-zero exit.
  - `TestImagesRemoveNeedsANumber`; `TestImagesRename` (exactly one number); more than one of
    `--save`, `--open`, `--rename`, `--remove` → refused.
  - `TestOpenFiles` on `host`: Windows `rundll32 url.dll,FileProtocolHandler <path>`; WSL
    `wslview <path>`, or `explorer.exe` with the `wslpath -w` path, whose exit status is ignored;
    macOS `open`; Linux `xdg-open`; no viewer → an error that suggests `--save`. Folders of earlier
    opens older than a day are removed.
  - `TestCompleteImages`: refs first, then the task's numbers with their names; `attach` completes
    file names for its second argument.
- [ ] **Step 2:** `go test ./internal/render ./internal/desktop ./internal/cli -run 'Image|Attach|Open|Detail'` → FAIL.
- [ ] **Step 3: Implement.** `--save` has a `NoOptDefVal`, and one argument that is not a number is
  its path, wherever it stands. `attach`'s help says that over SSH the clipboard is the remote
  machine's, that a screenshot synced to a public repository is public, and that images go two
  weeks after the ticket is closed.
- [ ] **Step 4:** `go test ./internal/render ./internal/desktop ./internal/cli` → PASS.
- [ ] **Step 5: Run it for real** in a scratch repository: attach a file and the clipboard, view,
  save, open. **Step 6: Commit** `feat: tasker attach and tasker images`.

### Task 9: TUI: attach to and open from the task under the cursor (o9/a13dc9e)

Spec §TUI, without the new title and dragged files.

**Files:**
- Create: `internal/tui/images.go`
- Modify: `internal/tui/model.go` (`Source`, `Options`, `Update`), `internal/tui/keys.go`,
  `internal/tui/detail.go`, `internal/tui/sync.go` (`synced` calls `RefreshImages`), `internal/cli/tui.go`
- Test: `internal/tui/images_test.go`, `internal/tui/fixtures_test.go` (`fakeSource`)

**Interfaces — produces:**

```go
// Source, with App's own signatures
AttachImages(ref string, imgs []picture.Prepared) ([]task.Image, error)
ImageFiles(ref string, numbers []int) ([]task.ImageFile, []task.MissingImage, error)
ImageState(img task.Image) task.ImageState
RefreshImages()
// Options, called outside the update loop; nil switches the key off
ReadClipboard func() (picture.Prepared, error)
OpenImages    func(files []task.ImageFile) error
```

- [ ] **Step 1: Write the failing tests:**
  - `TestAttachKey` for `ctrl+v`, `alt+v` and `p`: the bar says `reading the clipboard…`; after the
    message the source got one `AttachImages` for the cursor's task; marks are ignored.
  - `TestAttachKeepsItsTask`: `j` pressed while reading → the image goes to the first task.
  - `TestAttachTaskGone`: the task left the board while reading → no write, and an error that names
    the task.
  - `TestAttachWhileReading`: a second press reads once more, and both images land, in order.
  - `TestAttachErrors`: `ErrNoImage` and a `*NoClipboardError` show as the desktop package words
    them; on a header or a stub the key refuses as `n` does.
  - `TestAttachUndo`: `u` after an attach reverts it as one step.
  - `TestOpenKey`: `o` passes all files to `OpenImages`; images that are not here are named with
    their reason; a task without images says `no images`.
  - `TestPanelImages`: the panel shows the section `Detail` gives, states included; after a sync's
    result the state is asked again.
  - The key window tests pass, uncut at 80x24; `TestKeyWindowItemsFollowTheTable` gets the new rows.
- [ ] **Step 2:** `go test ./internal/tui` → FAIL.
- [ ] **Step 3: Implement.** Work in the background goes the way of `startSync`: a `tea.Cmd` that
  returns a message holding the task's id. The source is only touched in the update loop. Keys, in
  `groupNotes`: `ctrl+v` with `win: "ctrl+v p o"`, help `attach / open images`; `alt+v` is a further
  key of the same entry; `p` and `o` are `joined`; none has a rank or hint. The window has no row
  to spare at 80x24 (tried), so `L` and `n` share one: `win: "L n"`, help `edit labels / comment`,
  `n` `joined`. With that it fits.
- [ ] **Step 4:** `go test ./internal/tui ./internal/cli` → PASS.
- [ ] **Step 5: Commit** `feat: attach and open images in the TUI`.

### Task 10: TUI: images for a new task, and dragged files (o9/a13dc9e)

Spec §TUI.

**Files:**
- Create: `internal/desktop/paste.go`
- Modify: `internal/tui/images.go`, `internal/tui/inline.go` (`inlineEdit`, `editKey`, `saveEdit`),
  `internal/tui/create.go` (`writeCreate`), `internal/tui/model.go` (`tea.PasteMsg`), `internal/cli/tui.go`
- Test: `internal/desktop/paste_test.go`, `internal/tui/images_test.go`

**Interfaces — produces:**

```go
// desktop: the image files a paste names; nil unless the whole text is paths of
// files that exist and hold an accepted format.
func PastedImages(text string) []string
// tui.Options, called outside the update loop
ReadPasted func(text string) ([]picture.Prepared, error) // nil, nil: the paste is not image files
```

- [ ] **Step 1: Write the failing tests:**
  - `TestPastedImages`: a bare path; `'a b.png'`; `"a b.png"`; `a\ b.png`; two on one line; one a
    line; a space after the path, as herdr sends it; `file:///…%20…`; `C:\x\a b.png` under WSL goes through `wslpath -u`; a missing file, a
    text file, prose, and a mix of image and text file → nil; more than 64 KB → nil without a stat.
  - `TestCreateWithImage`: `c`, a title, `ctrl+v` → `1 image, added on enter`; again → `2 images, …`;
    `enter` → `Create` then `AttachImages` in one source `Command`, and one step to undo.
  - `TestCreateDropsImagesOnEsc`; `p` types a letter there.
  - `TestCreateWaitsForTheClipboard`: `enter` while reading makes no task yet; when the image
    arrives the task is made with it; when the read fails the row stays open under the error.
  - `TestCreateAttachFails`: the task was made and the attach was not → the row closes, the cursor
    is on the task, and the bar shows the error.
  - `TestCreateInEditorKeepsImages`: `ctrl+e` with a held image: the saved task has it.
  - `TestRenameRefusesImages`: `ctrl+v` while renaming a task or a category changes nothing and says
    `finish the title first, then ctrl+v`.
  - `TestPasteAttaches`: in the normal mode a paste `ReadPasted` knows attaches to the cursor's task;
    any other leaves the bar alone.
  - `TestPasteWhileTyping`: a paste `ReadPasted` knows is held for a new task, as `ctrl+v` is, and
    never typed into the title; while renaming it is refused with the same message as `ctrl+v`; any
    other paste is typed as text, in order with the keys pressed after it.
  - `ReadPasted` as `internal/cli/tui.go` wires it: `herdr-paste-1798638165141669100.png` gives an
    image with no name; `herdr-paste-notes.png` keeps its name.
- [ ] **Step 2:** `go test ./internal/desktop ./internal/tui` → FAIL. **Step 3: Implement**; held
  images live on `inlineEdit`, so that closing the row drops them, and a late read finds its row by
  pointer. **Step 4:** the same run → PASS.
- [ ] **Step 5: Try it with the user**, in their terminal, with a real screenshot: on a task, on a new
  task, `u`, `U`, `o`, and a dragged file. **Step 6: Commit** `feat: images for a new task, and dragged files`.

### Task 11: MCP: agents see the images (l3/0cc7600)

Spec §MCP.

**Files:**
- Create: `internal/mcpserver/image.go`
- Modify: `internal/mcpserver/read.go`, `internal/mcpserver/render.go` (`viewBlock`), `internal/mcpserver/server.go`
- Test: `internal/mcpserver/image_test.go`

**Interfaces — consumes:** `App.ImageFiles`, `App.ImageState`, `App.RefreshImages`, `render.ImageLines`,
`render.MissingReason`. **Produces:** the tool `view_images(task_ref string, numbers []int)`.

- [ ] **Step 1: Write the failing tests:**
  - `TestViewTasksListsImages`: `## Images` with the lines of `render.ImageLines`, before
    `## Subtasks`; none without images.
  - `TestViewTasksDescribesImages`: the description names `view_images` and says to look at the
    images before starting on a ticket.
  - `TestViewImages`: per image a text `image 1: login-overlap.png`, then `ImageContent` with the
    exact bytes and `image/png`; `numbers: [2]` gives only that one; an unnamed one is `image 2`.
  - `TestViewImagesMissing`: the reason as text in its place, no error; a ticket without images →
    the text `d9/ee24358 has no images`; an unknown number → an error.
- [ ] **Step 2:** `go test ./internal/mcpserver` → FAIL. **Step 3: Implement**, calling `RefreshImages`
  first in both tools, since a sync in another process moves refs without moving the board.
  **Step 4:** `go test ./internal/mcpserver ./internal/cli` → PASS.
- [ ] **Step 5: Commit** `feat: view_images over MCP`.

### Task 12: README and the whole suite

- [ ] **Step 1: README.** §Commands and §The TUI: the commands and keys. §MCP server: `view_images`.
  §Sharing the board: images travel with sync, go two weeks after the ticket is closed, are stored
  at 256 colours unless `--original`, and **a screenshot synced to a public repository is public,
  and removing it does not take it back**. §Where the tasks live: `refs/tasker/images/`.
- [ ] **Step 2:** `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass; `GOOS=windows`
  and `GOOS=darwin` `go vet ./...` pass.
- [ ] **Step 3:** commit `docs: images in the README`, then run the suite on Windows as CLAUDE.md says.
