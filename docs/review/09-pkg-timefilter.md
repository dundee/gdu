# `pkg/timefilter` review

> **Remaining on main (2026-12-02):** 🟡 0 partly fixed · ⬜ 7 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### ⬜ 1. [Medium] Durations overflow silently and invert the filter (Confirmed)
- **Status:** ⬜ `parseDuration` unchanged, now at `internal/timefilter/timefilter.go` (moved in #752).
- **Where:** `timefilter.go:204-223`
- **Problem:** `time.Duration(value) * 365 * 24 * time.Hour` and `total += duration` are not overflow-checked. `time.Duration` tops out at about 292 years. Reproduced:
  - `--max-age 293y` → −2557415h → `since=2318-08-13`. *Every* file is excluded.
  - `1000y`, `200y200y` and `106752d` behave the same way.
  - With `--min-age 300y` the bound moves into the future, so *every* file is included, which is the opposite of what the user asked for.

  `strconv.Atoi` only catches values beyond int64.
- **Why it matters:** "Older than 500y", meaning "everything", is a plausible thing to type. The result is silently wrong, and `FormatForDisplay` shows a date in the future without comment.
- **Suggestion:** Check for overflow before multiplying and adding:
  ```go
  const maxD = time.Duration(math.MaxInt64)
  if value > int(maxD/unit) || total > maxD-time.Duration(value)*unit { return 0, fmt.Errorf("duration %q is too large", input) }
  ```
  Alternatively, compute the bound with `now.AddDate(-years, -months, -days)` and accept arbitrary ages. That also makes `y` and `mo` calendar-exact. `0s`/`0d` should probably be rejected for `--max-age` too: it means "files modified in the future only".

### ⬜ 2. [Low] Two independent `loc` parameters can shift date-only bounds by a day (Confirmed, latent)
- **Status:** ⬜ `IncludeByTimeFilter` and `FormatForDisplay` still take their own `loc`.
- **Where:** `timefilter.go:29`, `timefilter.go:78`, `timefilter.go:148`
- **Problem:** A date-only bound is parsed as midnight in the `loc` given to `NewTimeFilter`. When matching, it is converted with `.In(loc)` using the `loc` given to `IncludeByTimeFilter`. If the two differ, `boundDate.Day()` can be the previous day: UTC midnight is 19:00 the previous day in New York. Both current callers (`cmd/gdu/app/app.go:463-481`, `tui/tui.go:719-725`) pass the same `time.Local`, so nothing is broken today, but the API invites the mistake.
- **Suggestion:** Store `loc` in `TimeFilter` and drop the parameter from `IncludeByTimeFilter` and `FormatForDisplay`. Better still, see the design suggestion below.

### ⬜ 3. [Low] Date-only bounds are recomputed for every file (Confirmed)
- **Status:** ⬜ `includeByTimeBound` still builds the date bounds per call.
- **Where:** `timefilter.go:146-161`
- **Problem:** `IncludeByTimeFilter` runs for every file during the scan (`app.go:479-481`). For date-only bounds it calls `In(loc)` and `time.Date(...)` each time, which costs a zone lookup per call, and it copies a `TimeBound` struct per bound per file. Across tens of millions of files this adds up to roughly seconds of CPU that is spent for nothing.
- **Suggestion:** Resolve every bound to a single instant in `NewTimeFilter`: `since`-date → that midnight (inclusive), `until`-date → next midnight (exclusive). Matching then becomes `!mtime.Before(lo) && mtime.Before(hi)`. Keep the original strings for `FormatForDisplay`.

### ⬜ 4. [Low] Upper-case `M` means minutes, a likely trap (Confirmed)
- **Status:** ⬜ Unchanged.
- **Where:** `timefilter.go:175`; the test `"uppercase"` at `timefilter_test.go:316-320` asserts this behaviour
- **Problem:** The input is lower-cased, so `--max-age 6M`, which many users write to mean six months (as in ISO 8601 or `date`-style conventions), becomes six minutes. `mo` is the only spelling for months.
- **Suggestion:** Reject `M` as ambiguous (in the error, suggest `mo` or `m`), or accept `M` = months and `m` = minutes, case-sensitively. Also accept the common long forms (`min`, `month(s)`, `day(s)`, `year(s)`).

### ⬜ 5. [Low] Contradictory bounds are accepted silently (Confirmed)
- **Status:** ⬜ Unchanged.
- **Where:** `timefilter.go:29-75`
- **Problem:** `--since 2026-06-01 --until 2026-01-01`, or `--max-age 1d --min-age 7d`, produce an empty result with no warning.
- **Suggestion:** After construction, compare the effective lower and upper instants and return an error such as `"--since/--max-age is after --until/--min-age"`.

### ⬜ 6. [Nit] Error messages
- **Status:** ⬜ Unchanged.
- **Where:** `timefilter.go:182`, `timefilter.go:191`, `timefilter.go:249`; wrapper at `app.go:475`
- **Problem:**
  - The parse error quotes the *normalised* input (lower-cased, spaces removed), not what the user typed.
  - The full chain reads "invalid time filter: invalid --max-age value: invalid duration format …", which says "invalid" three times.
  - Timestamps without a zone (`2026-01-02T10:00:00`) and `YYYY-MM-DD HH:MM` are rejected. That is fine, but the message could say "RFC3339 requires a zone, e.g. 2026-01-02T10:00:00Z or +01:00".
- **Suggestion:** Quote the original string, drop one layer of the wrapping, and give an example in the message.

### ⬜ 7. [Nit] Small cleanups
- **Status:** ⬜ Unchanged.
- `parseDuration` compiles its regexp on every call (`timefilter.go:178`). Hoist it to a package-level variable.
- `since`/`until` are `[]*TimeBound` slices of pointers to small structs. Plain values, or two `time.Time`s after design suggestion 1, are simpler.
- `FormatForDisplay` returns a string with a leading space and a "Filtered by:" prefix, so it mixes presentation into the package. Return the parts and let the TUI format them.
- The age window (`max-age`/`min-age`) is fixed at start-up `now`. For a long-running TUI session with rescans it does not move. Document this, or recompute it on rescan.

## Design suggestions

- ⬜ **Normalise at construction (S).** Represent the filter as `lo, hi time.Time` plus `hiInclusive bool`, or as a half-open interval, computed once in `NewTimeFilter`. This removes `TimeBound`'s two-pointer union, the per-call `loc`, the per-file `time.Date`, and the AND loop over slices. It fixes findings 2 and 3 and makes finding 5 trivial.
- ⬜ **Calendar-aware ages (S).** Use `now.AddDate` for `y`/`mo`/`w`/`d` so that `--max-age 1y` means "since this date last year", and keep plain `Duration` for `h`/`m`/`s`. The overflow problem goes away as well.

## Test gaps

- ⬜ Overflow and boundary cases: `292y` vs `293y`, `106751d` vs `106752d`, `200y200y`, and `0s` for both max-age and min-age.
- ⬜ `--since` later than `--until` (and the same with ages), with the expected error once finding 5 is fixed.
- ⬜ A date-only bound matched with a different `loc` than it was parsed with, to pin the behaviour or the API change.
- ⬜ `until` date-only on a DST transition day in a zone where midnight does not exist (e.g. `America/Santiago` or `America/Havana`).
- ⬜ Inputs with tabs or other whitespace, `+5d`, and `5D` vs `5M` (an explicit decision about months vs minutes).
- ⬜ A benchmark for `IncludeByTimeFilter` with date-only bounds.
