Trawl: search my notes folders from the terminal.

## Install

    go install .

## Use

Build the index once:

    trawl index ~/notes

To search more than one folder, give them all; every search then goes
through all of them, and the results show each note's full path, so you can
tell where it lives:

    trawl index ~/notes ~/transcripts

The folders can be anywhere, but one can't be inside another.

After that there is no need to run it again. Each search first catches up
with every folder: it reads the notes added or changed since the last
search (going by each file's size and modification time), drops the ones
that were deleted, and saves the result, so the rest of the notes are not
read again. A note that can't be read is left out with a warning. If a
folder itself is gone, for example because it lives on a drive that isn't
mounted, the search warns about it and goes through the other folders; the
folder's notes stay in the index and are back in searches, without being
read again, as soon as the folder is. If no folder can be read, the search
stops with an error instead of reporting no notes. The index is only a copy
of what is in your notes, so if it can't be read, because an older version
of trawl made it or the file is damaged, the search says so in one line,
builds it again for the same folders and carries on. Run `trawl index`
again only to change which folders are indexed (name them all again), or to
see what is skipped with `--skipped`.

Then search; the best matching notes come first:

    trawl search dentist floss
    trawl search -n 3 lisbon trip

Case and accents don't matter, so `muller` finds Müller and `Müller` finds
Muller; likewise `besancon` and Besançon, `lefevre` and Lefèvre. Letters that
are usually spelled out without their accent count as spelled out: `strasse`
finds Straße, `soren` finds Søren, `coeur` finds cœur. This holds however
the accent was written, including text pasted from a PDF, where an ö often
arrives as an o followed by a separate accent mark, and ligatures such as ﬁ.

Raised and lowered digits count as ordinary ones, so `CO2` finds CO₂ and
`CO₂` finds CO2; likewise `H2O` and H₂O, `δ18O` and δ¹⁸O. As papers mark
footnotes with raised digits, a word that ends in them is also found without
them: `retreat` finds "retreat¹", and `Ca2` and `Ca` both find Ca²⁺.

The German umlauts also match their spelled-out form, in both directions:
`Mueller` finds Müller, `Schroedinger` finds Schrödinger, and `Köhler`
finds Koehler. Once a note has the umlaut, all three spellings find the
same notes: with Zürich in your notes, `Zürich`, `Zuerich` and `Zurich` each
find Zürich, Zuerich and Zurich. Without a note that has the umlaut, an oe
is taken as written and a bare o never stands for one, since otherwise
`poet` would find pot: then `Schroedinger` finds Schroedinger and
Schrödinger, `Schrodinger` finds Schrodinger and Schrödinger, and only
`Schrödinger` finds all three.

A word also finds its other English forms: `glacier` finds glaciers, `bee`
finds bees, `drill` finds drilled and drilling, and `studies` finds study.
Notes with the word spelled as you typed it come first, so `glacier` lists
the notes saying glacier ahead of those that only say glaciers, and `glaciers`
the other way round. This covers plurals and the -s, -ed and -ing endings,
not irregular forms such as mice for mouse, and not endings that change what
a word means, so `experiment` doesn't find experience.

A word that is in none of your notes, in any form, is taken for a typing
slip: trawl searches for the closest word that is in your notes instead, and
says so before the results:

    $ trawl search permafrsot
    No note has "permafrsot"; showing "permafrost" instead.

Closest means the fewest letters added, left out, changed or swapped with the
next one, at most one for a word of three to five letters and at most two for
a longer one; if several words are as close, the one in the most notes wins.
This works for names too, so `Schrodingr` finds Schrödinger and `Besancn`
finds Besançon, and for the words of a phrase and for words marked with `+`
or `-`. Words of one or two letters, words with digits and words ending in
`*` are never changed, and if no word is close enough the search goes ahead
as typed. With `--title`, a word that is in some note's text, though not in a
title, is left as it is.

To get exactly what you typed, add `--exact`. It switches all of the above
off for that search: accents and umlaut spellings, other forms of a word,
raised and lowered digits, and corrections. Only case is still ignored:

    trawl search --exact Mueller
    trawl search --exact glacier --title

The first lists only the notes that spell the name Mueller, not Müller or
Muller; the second only titles with glacier, not glaciers. A word that is in
no note gives "No matching notes." instead of a correction, so `--exact`
also checks that a word really is nowhere. Phrases, `*`, `+` and `-` work as
usual, and so do the other options. A footnote mark after a word, as in
"retreat¹", still doesn't stop `retreat` from finding it. Since the index
keeps words with their accents and forms folded together, an exact search
reads the notes that hold the word in any spelling again to check how they
spell it, so it can take a little longer for very common words.

To find words standing together, put them in quotes. Only notes containing
the phrase are listed:

    trawl search "ice core"
    trawl search "ice core" greenland

In the second search every result has "ice core", and those that also mention
greenland come first. Punctuation and line breaks between the words don't
matter, so `"ice core"` also finds "ice-core", or "ice" ending one line and
"core" starting the next. For the same reason a search for `e-mail` finds
"e-mail" and "e mail" but not notes that merely contain "e" and "mail".
As with single words, `"drilled ice core"` also finds "drilling ice cores",
after the notes with the phrase as typed.

To match every word that starts a certain way, end it with `*`:

    trawl search 'glaci*'
    trawl search 'glaci*' --tag interview --from 2019 --in 2019/interviews

`glaci*` finds glacier, glaciers, glaciology and so on, but not englacial.
It counts as one search word however many words it matches, and works
everywhere a word does: with `+` and `-`, in phrases (`"ice cor*"` finds "ice
core" and "ice coring"), with `--title`, and with the tag, date and folder
limits. Keep the quotes: without them zsh stops with "no matches found", and
bash replaces `glaci*` with the names of any files in the current folder that
start with glaci.

To insist on a word, put `+` in front of it; to leave out every note that
mentions a word, put `-` in front of it. This lists only notes with both
permafrost and roads, minus any that mention methane:

    trawl search +permafrost +roads -methane

Unmarked words are optional: they decide the order but don't rule anything
out, so `trawl search +roads permafrost -methane` lists every note with roads
and without methane, those also mentioning permafrost first. Phrases take the
marks too: `-"ice core"` leaves out notes with that phrase but not ones that
merely contain "ice" and "core" apart. A quoted phrase is already required, so
`+"ice core"` is the same as `"ice core"`. A search needs at least one word or
phrase to look for besides the ones it leaves out. To leave out a word that is
also one of the search flags, such as `n` or `index`, write it after `--`:
`trawl search roads -- -n`.

To look only at note titles, add `--title`. The words, phrases and `+`/`-`
marks work the same way:

    trawl search --title "ice core"

A note's title is the `title:` line in the front matter block at its top
(the block between two `---` lines that also holds tags and date), or, if
there is none, its first Markdown heading (`# …`, `## …` and so on, ignoring
code blocks), or, failing both, its file name without the extension. Title
hits show the title line; notes found by their file name are listed without
a line.

To search only notes that carry a tag, add `--tag`; give it more than once
to require several tags. With no search words it lists every note with the
tag, oldest first, showing each note's date and title line:

    trawl search --tag interview permafrost
    trawl search --tag interview
    trawl search --tag interview --tag glaciology -methane

Tags are read from the same front matter block as the title, written inline
or one per line:

    tags: [glaciology, interview]

    tags:
      - glaciology
      - interview

Case and a leading `#` don't matter, and a tag also matches the tags nested
under it, so `--tag project` finds notes tagged `project/ice-core`. A tag
listing shows every matching note unless you limit it with `-n`. If no note
carries a tag at all, trawl says so, which catches typos.

To search only notes from a span of time, add `--from`, `--to` or both. Each
takes a year, a month or a day, and both ends are included, so this searches
from 1 March 2019 to 31 December 2021:

    trawl search permafrost --from 2019-03 --to 2021
    trawl search --from 2019-03 --to 2019-03

As with tags, dates and no search words list every note in the span, oldest
first. A note's date is the `date:` line in its front matter (`2019-03-12`,
optionally followed by a time); or, if there is none, a date at the start of
its file name, as in `2019-03-12-interview-miriam-katz-on-methane.md` or
`20190312 interview.md`; or, failing both, the day the file was last
changed. A note in a folder named for a year, such as
`2019/interviews/cat-labs.md`, keeps that day only if it falls within 2019;
a note last changed in another year is dated just `2019`, so editing an old
note doesn't move it to today. A month folder right inside the year folder,
and a day folder right inside that, narrow this down: `2019/03/cat-labs.md`
keeps its day only if it is in March 2019 and is otherwise dated `2019-03`,
and `2019/03/12/cat-labs.md` is always from 12 March 2019. The innermost
year folder counts.

A note dated only by a year (or a month) is found by a span that takes in
the whole year (or month), such as `--from 2019 --to 2019` or `--from 2018`,
but not by one that covers only part of it, such as `--from 2019-03`, since
it may be from outside those months. Listings show such a note's date as
`2019` or `2019-03`, ahead of the notes with full dates in that year or
month.

To stay inside a folder, add `--in`. The folder counts from your notes
folder (from each of them, if you indexed several) and includes everything
below it:

    trawl search permafrost --in 2019
    trawl search permafrost --in 2019/interviews

In a folder name, `*` matches any one folder and `**` any number of them,
so these find the drafts folder of every year, and every folder called drafts
at any depth:

    trawl search permafrost --in '*/drafts'
    trawl search permafrost --in '**/drafts'

Keep the quotes around wildcards; otherwise, when you are inside your notes
folder, the shell expands them before trawl sees them. Give `--in` more than
once to search several folders. Case doesn't matter. An absolute path or one
starting with `.` or `..` counts from where you are instead, so
`trawl search permafrost --in .` searches the folder you're in, and with
several indexed folders `--in ~/transcripts` keeps to just that one, while
`--in ~/transcripts/2019` keeps to its 2019 folder. As with tags and dates,
`--in` with no search words lists every note in the folder.

To see what you worked on lately, add `--changed`. It looks only at the
notes changed since a moment you give, whatever their date, and lists the
most recently changed first, each with the time it was last changed:

    trawl search --changed today
    trawl search --changed 7d
    trawl search --changed 7d permafrost
    trawl search --changed 2w --in 2019/interviews

`today` means since midnight; `3d` the last three days and `2w` the last two
weeks, both counting today, so `1d` is the same as `today`; and a year,
month or day such as `2026-12-01` means since the start of it. With no
search words every such note is listed, with its title line. Search words
narrow the list down and show the best matching line instead; a note with
more of your different words and phrases still comes before one with fewer,
and then one with more of them spelled as typed, but after that the most
recently changed comes first.
`--changed` combines with `--tag`, `--from`, `--to` and `--in`.

Each hit shows its score (with `--changed`, when it was changed), the full
path to the note with a line number
(`path:412`, which most editors and terminals can jump to), and that line.
The line shown is the one containing the most of your quoted phrases, then the
most of your different search words and phrases, then the most of them spelled
as typed; if several tie, the earliest wins.

Trawl indexes `.md`, `.markdown`, `.txt` and `.text` files in every subfolder,
skipping hidden files and folders such as `.git` or `.obsidian`. Symbolic
links are not followed. `trawl index` reports how many files it left out; to
see each one and why, add `--skipped`:

    trawl index --skipped ~/notes

The notes indexed plus the files skipped add up to what
`find ~/notes -type f` counts, except that symbolic links are listed too and
files inside unreadable folders can't be counted.

Notes can be UTF-8 or Latin-1 (including the Windows-1252 variant that older
Windows editors saved); any note that isn't valid UTF-8 is read as
Windows-1252.

Matching is on whole words, ignoring case and accents and taking in their
other forms. Notes containing more of your different search words and phrases
always come first, then notes containing more of them spelled as typed; notes
alike in both are ranked with BM25.

## Where the index lives

By default the index is `trawl/index.gob` inside your user cache folder
(`$XDG_CACHE_HOME` or `~/.cache` on Linux, `~/Library/Caches` on macOS).
To put it somewhere else, pass `--index FILE` to every command, or set
`TRAWL_INDEX=FILE` in your environment. Beside it is a small
`index.gob.checked` file, where a search that finds nothing to change notes
when it caught up, rather than writing the whole index again.

## What the index covers

    trawl status

shows where the index file is, how big it is and when it was written, then
each folder it covers with how many notes it holds and when a search last
caught up with it, and the total:

    Index file: /home/dee/.cache/trawl/index.gob, 14.2 MB, written 2026-12-07 14:32 (5 minutes ago)

    Folder                 Notes  Last caught up
    /home/dee/notes          520  2026-12-07 14:32 (5 minutes ago)
    /home/dee/transcripts    120  2026-12-05 09:10 (2 days ago)
      cannot be read now: no such file or directory; searches leave it out until it can

    640 notes in 2 folders.

Status doesn't catch up itself, so the counts are as of the last search; run
any search to bring them up to date. A folder that can't be read right now
is flagged under its line. If the index file is damaged or from an older
version of trawl, status says so and which folders the next search will
build it again from.
