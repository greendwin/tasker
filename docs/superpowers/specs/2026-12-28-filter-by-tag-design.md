# Filter by `#tag` — design

Agreed with the user on 2026-12-28 (two rounds of proposals). Story ab2/37c3ec2, task
o1/5fe91dd. It extends §Matching and §TUI of `2026-12-26-search-design.md`.

## Intent

Typing `#tag` in the TUI's filter narrows the tree to the tasks with that label, together
with any other text. `Tab` completes the tag.

## Matching

- A word of the search text that starts with `#` is a tag. It is part of the shared text
  rules, so it works in the TUI's `/`, in `tasker search '#plan auth'` and in the `text` of
  the MCP tool `list_tasks`.
- A tag matches a task that has a label starting with what follows the `#`, in any case:
  `#pl` finds `plan`, `#todo` finds `todo` and `todo/ui`.
- A tag looks only at labels, never at the title, alias or description. A `#` inside a word
  (`C#`) is plain text. There is no escape: `123` finds a title with `#123`.
- A lone `#` matches every task with at least one label. tasker's own `t:` labels do not
  count.
- Every tag and every other word must match, in any order.
- `--label` and the MCP argument `label` stay exact.
- In bash an unquoted `#plan` is a comment, so the help shows it in quotes.

## Completion in `/`

- `Tab` completes the tag the cursor is in or right after. The label replaces the whole
  word after the `#`, and the cursor goes to its end.
- `Tab` again picks the next label that starts with what was typed, `shift+tab` the previous
  one; both wrap around. The first press skips a label that is already spelled in full, if
  there is another. Any other key, or a paste, keeps what is there and ends the cycle.
- The tree narrows to each picked label at once.
- On a word without `#`, or with nothing to offer, `Tab` does nothing.

### What is offered

- The labels of the tasks that the rest of the filter lets through: the other words, the
  view (`F2`–`F4`), and closed tasks only where `a` or `A` shows them. Rows kept only
  because they matched earlier do not count.
- Not offered: a label another tag of the text already spells in full, and a label that
  cannot be typed as one word (`task.ValidateLabel` refuses it).
- The label on the most of those tasks comes first; equal ones are in alphabetical order.
- During a cycle the list stays as it was at the first `Tab`.

### How it is shown

- While the cursor is in a tag, the labels on offer stand dimmed after the input on the
  status row, two spaces after the cursor's cell and between them:
  `[FILTER] #p   plan  prepare`. The picked one is in
  reverse video.
- The input has priority. The list gets the room that is left and is cut with `…`; labels at
  its start give way, also marked `…`, when the picked one would not fit.

## Unchanged

- The badge shows the text as typed (`FILTER #plan auth`). There is no new key outside the
  prompt.
- Completion is an optional hook of the prompt. The labels prompt (`L`) can use it later;
  that is a follow-up under the `TUI` story, u6.
