## Genre generation: the flow, end to end

There are three sources of the genre decision and one strict precedence order. The tagging run resolves them in this order and records which one won.

### The chain

```text
genres.txt                the 70-code taxonomy (code|name|definition), mirrored from the library list
out\library-genres.csv    the library's genre for each MP3, exported from the MP3 metadata (Shell/ID3)
        │
        ▼
sttpack tags --dir DIR
        │
        ├── for each pack:  1  library seed   (wins when present)
        │                   2  title hint     (wins when the title states the form)
        │                   3  model          (the fallback judgement)
        │
        ▼
pack .tags.genre = {code, confidence, source, reason}
        │
        ▼
sttpack tags-review  →  out\tags-review.csv   (agreement + review queue)
sttpack info         →  shows the genre with its source
mark-tags-reviewed   →  sign-off
```

### Step 1 — the library seed (highest priority)

At the start of a `tags` run the builder loads `out\library-genres.csv` once. For each pack, after the model has produced the keyword arrays and its own genre opinion, the code does:

1. look up the pack's `source.file` in that CSV → `"06b Exposition - New testament"`;
2. take the leading code → `06b`;
3. check the code exists in `genres.txt`;
4. if yes, **replace** the model's genre with the library's:

```json
"genre": {
  "code": "06b",
  "confidence": 1.0,
  "source": "library",
  "reason": "genre from the library's MP3 metadata; model suggested 07d"
}
```

The model's opinion is not lost — it is in the `reason`. Where the CSV has no entry, or the code is not in `genres.txt`, nothing happens and the next rule applies.

That is why the corpus result is **243 exact, 0 disagree**: for every pack with library metadata, the library's choice is the answer, by construction.

### Step 2 — the title hint (mechanical, level with step 1 in confidence)

`TitleCodeHint(title)` decides from the title alone where the title states the *form*:

| Title pattern | Code | Example |
|---|---|---|
| starts with a Bible book name → New Testament book | `06b` | `1 Peter part 2: 1 Peter 1 — …` |
| starts with a Bible book name → Old Testament book | `06a` | `Joshua - part 01 - Preparation` |
| mentions "Old Testament" / "New Testament" | `06a` / `06b` | `A Beginner's Guide to Reading through the Old Testament` |
| names an art form — novel, literature, poetry, theatre, film, cinema, painting, architecture, art | the arts subcode (`11b`, `11e`, `11f`, `11g`, `11a`) | `20th Century Literature 1: Hardy to Joyce` → `11e` |

When it fires, the result is `confidence 1.0`, `source: title`. It exists because the 3B model was choosing by *theme* ("an American novel about capitalism" → `10d Economics`) instead of by *form* — and the library's convention is form-first. In the run that introduced it, all 14 decisive-title packs matched the library exactly.

This step runs **before** the model and decides whether stage one (section) is needed at all: if the title decides `06` or `11`, the section question is skipped.

### Step 3 — the model, two stages (the fallback judgement)

Only when neither the library nor the title decides. The model is not asked "pick one of 70" — that failed, badly (the arts family was never chosen, 0 of 14 matched). It is asked twice:

1. **Section** (11 families, with one-line descriptions): `{"family":"07","reason":"…"}`
2. **Subcode** (only the 2–14 codes of that section, definitions in view):
   `{"topics":[…],"people":[…],"works":[…],"scripture":[…],"genre":{"code":"07d","confidence":0.85,"alternative":"","reason":"…"}}`

Each stage retries up to three times on a malformed reply or a code outside the allowed list; the tail reply is salvaged if it was cut at `max_tokens`. Result: `source` empty (= model), the model's own confidence.

### The precedence, as a decision table

| # | Condition | Code written | confidence | source |
|---|---|---|---|---|
| 1 | `out\library-genres.csv` has this file and the code is in `genres.txt` | library's | 1.00 | `library` |
| 2 | no library entry; the title names the form | title-derived | 1.00 | `title` |
| 3 | neither; model section + subcode | the model's | its own | *(empty)* |

The three sources do not compete inside the pack: the pack stores exactly one `genre`, the one that won, with `source` saying which rule decided it. That is the audit trail.

### After the decision

- **`sttpack tags-review`** rebuilds `out\tags-review.csv`, comparing the pack's code with the library CSV: `agrees = yes / family / no / blank`. With seeding on, a pack *with* library metadata cannot disagree — so any `no` row is either a pack without metadata or a pre-seeding tag awaiting `--upgrade`; it sorts first.
- **`sttpack info <pack>`** prints the genre with its name, confidence and source.
- **`mark-tags-reviewed`** sets `reviewed`, re-syncs the hash; a later transcript edit makes the pack stale-and-reviewed, the same guard as abstracts.
- **Regeneration**: a plain `tags --dir` run regenerates stale packs; `--upgrade` where the prompt version differs; reviewed-and-stale skipped unless `--regenerate-reviewed`.

### The one structural weakness to remember

The library seed is matched **by filename** — `source.file` against the `file` column of the CSV. Two packs in the 245 did not join, hence `243 exact … 2 without library genre`. The fix planned for a later sitting is to capture the MP3 tags **inside the pack at transcription time** (`source.tags.genre`, read with `dhowden/tag`): then step 1 has the library's genre by identity rather than by string matching, and the CSV becomes a backfill for old packs only. Until then, step 1 stands as described, and `agrees = blank` flags the join misses for a human look.

---