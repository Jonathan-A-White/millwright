# mw-scorer: the local phoneme scorer

The scorer `mw grist score --engine local` talks to. It listens to a clip of
someone reading a target text aloud and says, word by word, which phonemes it
expected, which it heard, and what went wrong. It runs on this host, on CPU,
with a free model: nothing leaves the host.

It is one Python process (standard library HTTP, torch on CPU) listening on
`127.0.0.1:8765` as the systemd user unit `mw-scorer.service`.

<!-- toc -->

- [Install](#install)
- [Measuring, and the log](#measuring-and-the-log)
- [The way back](#the-way-back)
- [The contract](#the-contract)
- [How it scores](#how-it-scores)
- [Hebrew](#hebrew)
- [Greek](#greek)
- [A woven reading](#a-woven-reading)
- [What it is tuned for](#what-it-is-tuned-for)
- [Known limits](#known-limits)
- [Tests](#tests)

<!-- /toc -->

## Install

1. **Hand step (root):** `sudo apt install espeak-ng`. The scorer reads the
   target's expected phonemes from espeak-ng. `install.sh` never runs `sudo`; without espeak-ng it
   stops before changing anything, saying so.
2. `contrib/scorer/install.sh`. It makes, then waits for `/health`:
   - `~/.local/share/mw-scorer/venv`, a venv with every package pinned in
     `requirements.txt` (CPU-only torch; ~0.9 GB). It uses `uv` when it is on
     PATH, else `python3 -m venv` (which needs `python3-venv`).
   - `~/.local/share/mw-scorer/app`, a copy of `mw_scorer/`, so the unit never
     runs from a worktree. The copy holds an `install-unfinished` file until
     `/health` has answered, so an install that failed differs from the
     checkout and the next after-landing runs it again.
   - the model `facebook/wav2vec2-lv-60-espeak-cv-ft` at a pinned revision in
     `~/.cache/huggingface` (**~1.3 GB**, downloaded once; the unit then runs
     with `HF_HUB_OFFLINE=1` and never reaches the network).
   - `~/.config/systemd/user/mw-scorer.service`, enabled and started.

It ends by printing `curl -s 127.0.0.1:8765/health`, which answers
`{"status": "ok", ...}`. Run it again to update the code or the packages.

Settings go in `~/.config/mw/scorer.env` (optional; `systemctl --user restart
mw-scorer` after a change):

```sh
MW_SCORER_HESITATION_SECONDS=0.8   # a gap longer than this before a word is a hesitation
MW_SCORER_THREADS=4                # CPU threads the model may use
```

## Measuring, and the log

Never send a test clip to the live scorer on `127.0.0.1:8765`: it works one request at a
time and the mill's readings wait behind it. `contrib/scorer/measure.sh` starts a private
one from the installed venv on a free port, prints `MW_SCORER_URL=<url>` and stops it on
exit (`measure.sh CMD...` runs CMD with that variable set, then stops it); docs/scorers.md
("Measuring") says more. The live scorer logs, to `journalctl --user -u mw-scorer`, one line
for each request it scored, `mw-scorer: scored audio=5.0s wall=0.4s`, and a `WARNING` line
when a request took over 60 s (`server.SLOW_SECONDS`).

## The way back

```sh
systemctl --user disable --now mw-scorer
rm ~/.config/systemd/user/mw-scorer.service ~/.config/mw/scorer.env
systemctl --user daemon-reload
rm -rf ~/.local/share/mw-scorer
rm -rf ~/.cache/huggingface/hub/models--facebook--wav2vec2-lv-60-espeak-cv-ft   # the model, 1.3 GB
sudo apt remove espeak-ng   # hand step, if nothing else uses it
```

## The contract

`docs/scorers.md` is the contract. `POST /score` takes
`{"target_text", "lang", "audio_wav_base64"}` or `{"segments", "audio_wav_base64"}`
(a woven reading, below) (a WAV file; mw sends 16 kHz
mono, anything else PCM is converted) and answers `200` with a ReadingResult:
`engine` `local`, one entry per target word in reading order plus one per added
word, each with `expected_phonemes` and `produced_phonemes` in ARPAbet (IPA
for a language other than English, see Greek below),
`error` (`none`, `omission`, `insertion`, `mispronunciation`, `hesitation`,
`not_reached`),
`accuracy` 0 to 100, `self_corrected`, and `start` and `end` (seconds in the
recording, from the CTC frames of the word's first and last produced phone;
`null` for an omission or a word not reached); then the reading's `accuracy` and
`seconds`. A bad request is a `400` with a plain line saying why; a failure of
the scorer is a `500`. `GET /health` answers `200` once the model is loaded.

## How it scores

1. **Expected.** Each word of the target, punctuation stripped, through
   espeak-ng (by `phonemizer`; `lang` `en` is read as `en-us`), IPA to ARPAbet.
2. **Produced.** The clip through the wav2vec2 CTC model, which emits espeak-ng
   IPA: the likeliest token per 20 ms frame, repeats collapsed, blanks dropped,
   each token keeping its time. IPA to ARPAbet, so both sides spell a phone the
   same way. A clip longer than 30 s is heard in windows (`windows.py`), because
   the model's cost grows with the square of what it hears at once: each window
   of about 30 s is cut where the clip is quietest within 3 s of that length,
   heard with 1 s of its neighbours for context, and keeps the tokens whose
   middle is in its own part, so no token is heard twice and the times are the
   whole clip's. A clip of 30 s or less is one pass.
3. **Aligned.** The expected phones end to end against the produced ones, by a
   weighted Levenshtein distance: a far phone, an added or a left-out phone
   costs 1; a near phone (vowel for vowel, voicing pairs such as T/D, the
   nasals, th-fronting, r/w) 0.5; the cot-caught vowels AO/AA 0.25. Each word
   takes the produced phones aligned to it. A long reading (over 200 phones) is
   aligned in sections between the stretches of 8 phones that the text and the
   reading share once each, and each section's table is kept in a band of 64
   phones either side of its best cell (made wider when the alignment reaches
   its edge), so the time is linear in the reading: 0.14 s at 300 s, 0.25 s at 600 s.
4. **Labelled**, one error per word:
   `omission` when nothing was heard for it; `mispronunciation` when its
   distance is 1 or more (one far phone, or two near ones); `hesitation` when
   the gap after the word before it is longer than 0.8 s; otherwise `none`.
   A reading may stop before the text does: the alignment is to the start of the
   text, at the cut (a whole number of words, at least one) where the distance to
   everything heard is least, and every word after the cut is `not_reached`
   (`produced_phonemes` `[]`, accuracy 0), never an `omission` and never given a
   stray phone. The reading's accuracy is then the mean over the words reached.
   Two or more phones between words are an attempt at the next word when
   close to it (it is then `self_corrected` if the final reading is closer),
   otherwise an `insertion`. Word accuracy is 100 × (1 − distance ÷ expected
   phones); the reading's is the mean over the target's words.

## Hebrew

`lang` `he` is modern Hebrew (the Israeli pronunciation), compared as IPA like Greek. The
target should be pointed: espeak-ng's `he` voice leaves most vowels out of bare letters.
`g2p.py` puts a pointed word in the form the voice reads (it spells out a word with a
dagesh, a shin or sin dot, a holam on a consonant or a cantillation mark), drops the
cantillation (U+0591 to U+05AF) and makes the dagesh of a bet, kaf or pe a stop;
`phones.py` folds the spellings of one Hebrew phone and marks the glottal stop and the e of
a first-letter shewa optional. A shewa inside a word is not said, and a yod after a
patah is (espeak-ng's own reading); the tests are `tests/test_hebrew.py`.

## Greek

`lang` `el` is modern Greek, monotonic letters (a verse as a Greek reader says it
today; Erasmian is not scored). espeak-ng's own `el` gives the expected IPA of
each word; the model's tokens are already IPA. ARPAbet is English's alphabet,
so for any language but English the two sides stay IPA and are compared by
`mw_scorer/phones.py`'s `ipa_cost`: stress, length marks and tone are dropped,
variants of one Greek phone are folded together (`_IPA_FOLD`: the vowel
qualities to Greek's five, [ç] to /x/, [ɲ ŋ ɱ] to /n m/, the tap and trill, ...),
a voicing pair or a vowel a step away (e/i, o/u, a/e, a/o) costs 0.5, and the
few pairs the model blurs because it had no Greek in its training (the voiced
fricatives ð and ɣ, m/n, θ/s) cost 0.25. Everything else costs 1, and the
labels and accuracy work as for English. A language with no table is compared
as IPA with the generic rules.

Inside a word, ντ, μπ, γκ and γγ are expected with their nasal (`n d`, `m b`,
`n ɡ`: Lampas teaches "PAN-do-te" for Πάντοτε), though espeak-ng's `el` says the
stop alone (pˈadote). The nasal is optional: a reading with it or without it scores
alike, 100 for either (`phones.with_optional_nasals`; `phones.Optional` phones cost
nothing to leave out in `align`). At the start of a word the stop alone is expected
(`d`, `b`, `ɡ`). To add one, give it a row in `_IPA_FOLD`,
`_IPA_NEAR_VOWELS` and `g2p._LANGS`, a pair of fixture clips in
`fixtures/make.sh`, and a test class beside `GreekFixtures`.

## A woven reading

`segments` (`[{"text", "lang": "en"|"el"|"he"}, ...]`, docs/scorers.md) in place of
`target_text` and `lang` is a reading in two languages. `server.parse_request` reads
either shape; `Scorer.score(..., segments=[(text, lang)])` scores it. Each segment goes
through its own espeak-ng voice (`g2p.expected_woven`; the backends are cached by voice,
so a request asking for both makes both) and the words are laid end to end. With two
languages every phone is IPA, and each expected phone is marked with its language
(`phones.speak`) so that `phones.woven_cost` compares what was heard as that word's
language: one cost function cannot fold the heard IPA for Greek and not for English,
because it is not told which word a phone is for until the alignment has matched it.
A woven word's result carries `segment` and `lang`. Segments of one language are
scored as that language alone. Tests: `tests/test_segments.py` (no model),
`WovenFixtures` in `tests/test_fixtures.py` (the English and Greek clips read one
after the other).

The Greek fixtures are espeak-ng's robotic voice, which the model hears worse
than the English one: the clean clip scores 93 with `πάντα` called a
mispronunciation; a human reading is what it is for and has not been tried.

## What it is tuned for

An eight-year-old reading English aloud, for a tutor that cares about
decoding: was the word on the page the word read? So it is lenient with what speech,
accent or the model blur (a near phone costs accuracy but alone is not called a
mispronunciation) and strict with a different consonant or a phone added or
dropped, which is how a misread word sounds ("cap" for "cat"). It is the free
scorer beside Azure's: tuning it against Azure is a later epic's work.

## Known limits

- The model's time and the alignment's are both linear in the clip (about 0.23
  s per audio second for the model on the Laptop, 4 threads; under 0.001 s for
  the alignment). A reading that shares almost nothing with the text, so that
  the alignment keeps reaching the edge of its band, falls back to the whole
  table and grows with the square; where two alignments cost the same inside a
  passage the reader skipped, the sectioned one may give the phones to other
  words than the whole table did (mw-gq6.667).

- Where the reading stopped is the best fit of what the model heard, so a
  last word the model barely heard may be `not_reached` where a careful ear
  would call it misread; and a skipped last word is `not_reached`, not an
  `omission`.
- The model hears vowels loosely, so one vowel swap alone ("cut" for "cat") is
  not called a mispronunciation: the word's accuracy drops to 83 and
  `produced_phonemes` shows the vowel heard. Two near swaps, or one far
  phone, are.
- The expected pronunciation is espeak-ng's American English. Other accents
  are forgiven only as far as near phones and the AO/AA merger go.
- One error per word: a mispronounced word that also came after a long pause
  is a `mispronunciation`. The first word is never a `hesitation`.
- A single stray phone between words is ignored, so a one-phone added word
  ("a") or a short "um" is not reported. An `insertion`'s text is the IPA
  heard, not a spelling.
- A self-correction is found when the first try comes right before the
  final reading and has two or more phones.
- Numbers and abbreviations are scored as espeak-ng reads them ("12" as
  "twelve").
- Speed: about 0.3–0.5 s for a short clip on 4 threads, after the two
  warm-up passes it makes while starting; it holds ~1.8 GB of memory.
- The fixtures are espeak-ng's own `en-gb-x-rp` voice: the model hears it
  cleanly, where espeak-ng's `en-us` voice it mishears even read right.
  Synthetic speech is not a child's; real clips are the next test.

## Tests

```sh
contrib/scorer/test.sh          # everything, the three fixture clips included (needs the install)
contrib/scorer/test.sh --pure   # the alignment and the HTTP face only, with any python3
contrib/scorer/test.sh --gate-note  # runs nothing; says so when the full run cannot run here
```

`fixtures/make.sh` remakes the four clips of "the cat sat on the mat" with
`espeak-ng -w`, offline: `clean.wav` (every word `none`), `cap.wav`
(`mispronunciation` on "cat"), `no-the.wav` (the first "the" an
`omission`) and `partial.wav` (only "the cat sat on": the last two words
`not_reached`). The clip that found the bug was the Governor's own voice and is
not in the repo: `test_align.py`'s `PartialReading` holds the phones the model
heard of it instead, by hand. The mw gate never needs torch: `contrib/scorer_test.go` runs
`test.sh --pure`, and the whole of `test.sh` only where the venv is installed; `make test` ends
with `test.sh --gate-note`, which prints NOT RUN where it was skipped, so a gate that passed on
`--pure` alone says so.
`MW_SCORER_URL=http://127.0.0.1:8765 go test ./infrastructure/scorer/` scores
`cap.wav` through mw's own client against the running unit.

To change a pin, edit `requirements.in` and remake `requirements.txt`:

```sh
uv pip compile --python-version 3.12 --index-url https://pypi.org/simple \
  --extra-index-url https://download.pytorch.org/whl/cpu --index-strategy unsafe-best-match \
  --emit-index-url --no-header --no-annotate requirements.in -o requirements.txt
```
