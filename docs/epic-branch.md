# The epic branch: an epic's stories build on each other

Design, mw-svhwiaj.4, 2026-12-23. The code was read at 327b536e: lines move, names stay.

In short: an epic's stories land on a branch of their own, `epic/<epic id>`, each as soon as its quick tests pass. One last
story runs every test once and puts the branch on main. One build story, `steps-land`, is enough to start.

<!-- toc -->

- [For the Governor](#for-the-governor)
- [1. What happens today when a story's branch is `epic/<id>`](#1-what-happens-today-when-a-storys-branch-is-epicid)
- [2. The next story starts when the last one's quick tests pass](#2-the-next-story-starts-when-the-last-ones-quick-tests-pass)
- [3. Quick tests at each step, everything once at the end](#3-quick-tests-at-each-step-everything-once-at-the-end)
- [4. Keeping level with main](#4-keeping-level-with-main)
- [5. What he sees before the piece lands](#5-what-he-sees-before-the-piece-lands)
- [6. When not to use it](#6-when-not-to-use-it)
- [7. The trial on Lampas History](#7-the-trial-on-lampas-history)
- [The build stories](#the-build-stories)

<!-- /toc -->

## For the Governor

History's next ten pieces will be built one on top of another: quick tests at each step, every test once at the end. I
expect about a day, not two or more. You were told it would come piece by piece; this way it comes whole.

Your choice is what you see until then:

- **A (I recommend): a second address.** Each piece is there within an hour of being built. It needs one more story first.
- **B: two arrivals,** arrows and journey first. About four hours more.
- **C: nothing** until it is whole.

## 1. What happens today when a story's branch is `epic/<id>`

Works as it is:

- **Making the branch.** mw never makes it, and refuses a path naming a branch origin lacks (`application/pathset.go:554`).
  By hand: `git push origin origin/main:refs/heads/epic/<id>`.
- **Worktree base.** Fetched, then cut from `origin/epic/<id>` (`application/dispatch.go:1968`, `:1836`).
- **Check and close-out.** Both measure against that branch (`application/check.go:548`, `application/next.go:2147`).
- **Deploy.** None: the rig's checkout is on main, so it is left alone (`infrastructure/rig/landing.go:1064`) and the
  command is not run (`application/afterlanding.go:586`).
- **Nightly run.** It reads origin's default branch (`infrastructure/rig/worktree.go:538`): all of main, as now. No test leaves it.
- **Data sources.** Chosen by rig and files (`domain/epicrules.go:260`), and brought level only before a batch's gate
  (`application/batchland.go:769`), so Septuagint data stories stay on main.

Breaks:

1. **Queue.** The landing mode is the rig's, whatever the branch (`application/nextqueue.go:61`): a step waits for a batch.
2. **Batch.** It takes one target branch at a time (`application/batchland.go:623`), so steps and main's stories wait for
   each other's gate: the whole suite (`application/gateturns.go:69`), a median of 71 minutes.
3. **Version.** Raised on the epic branch as on main (`application/batchversion.go:19`), so the two conflict when they meet.
4. **Changelog.** What's new is written under a version he never gets (`application/batchversion.go:33`).
5. **Merge slot.** A landing waits for the rig's (`application/next.go:1550`), held by a batch of main while it tests
   (`application/batchland.go:461`).
6. **Words.** The mail opens "after landing NOT RUN" (`application/nextmail.go:211`), and Postern asks him to check a step
   his phone does not have (`application/posternview.go:947`).
7. **Red.** A test failing on the epic branch alone is called "main is red" (`application/fileshare.go:53`), and a batch
   held on it holds the whole rig (`application/batchland.go:2045`).
8. **Tutor.** The mill reads its instructions from main only (`infrastructure/rig/grinds.go:20`).

`steps-land` cures 1 to 4 and 6, and the hold in 7, since no batch is made. `own-slot` cures 5. The name in 7, and 8, stay.

## 2. The next story starts when the last one's quick tests pass

Today a story is ready once the one before it is closed, and the batch closes it (`application/landedtail.go:266`). Until
then it keeps its files from the others (`application/dispatch.go:1019`), and all ten History stories name one feature file.

The change (`steps-land`): a story on an epic branch lands by itself, even on a rig that lands in batches. mw next trusts
the check that passed at its tip, as the queue does today (`application/next.go:2239`), moves the epic branch, closes the
story and starts the next in the same run (`application/landedtail.go:377`). If two steps ran side by side, the second is
merged and tested once on the result (`application/next.go:3137`). One wait stays: a check still queues for its host's gate
lock (`application/check.go:25`).

## 3. Quick tests at each step, everything once at the end

**Each step** runs `npm run test:reached` and its own one or two specs. mw check is not given such a line today
(`application/landing.go:534`): mw-svhwiaj.3 and then `steps-reached` do that.

**The end** is one more story, the landing story, with branch main, waiting on every step. It merges `origin/epic/<id>`, runs
`mw check` (the whole suite, then every spec changed since main, `application/specs.go:30`), and writes one What's new line
and one HOW TO CHECK IT for the piece. Then it lands like any story: one batch, one version, one deploy. This works today;
`landing-whole` makes the full run impossible to skip once checks are short.

**Who is told of a red:** first the landing story's Builder, who mends what is small or hands back naming the step. Then the
Mayor, by the usual mail, who files a story on the epic branch. The Governor only if the day he was given slips.

**Finding the guilty step.** Today a red batch is judged by which story changed the failing files
(`application/batchland.go:796`), never bisected (`application/batchfix.go:559`). Steps in a row need only git:

```
git bisect start origin/epic/<id> origin/main
git bisect run npx vitest run <failing file>; git bisect reset
```

Thirty commits take about five runs. The step is the first whose landed commit (in its close reason, `application/landing.go:693`)
holds the one git names. If the file passes at the epic branch's own tip, the meeting with main broke it: the landing Builder's.

## 4. Keeping level with main

When this was written nothing merged main into a branch others build on: only a trial that is thrown away (`application/next.go:2417`) and a
retry's rebase (`application/dispatch.go:2270`). main takes about 14 Lampas stories a day (median, 16 to 22 December).

The change (`level`): once a day, and by the landing story at the end, main is merged in, the tests the epic's own changes
reach are run, and it is pushed only when they pass. A conflict or a red pushes nothing and mails the Mayor; the steps go on.
Not at every step: each merge makes the next landing test again. Built: `mw epic level` (mw-svhwiaj.12).
While the landing story is claimed or queued for a batch, the level leaves the branch to it (mw-svhwiaj.29).
A step that waits on a story landed on main needs it first.

## 5. What he sees before the piece lands

Nothing today: no step is deployed (`application/afterlanding.go:586`). What each choice costs:

- **A second address** (`preview`, size M). Once: a site and certificate, and the address allowed at the backend so that the
  tutor answers. Each step: a build and a copy, 16 minutes at most (batch 1076, closed to live). Not a folder of the
  live address: a step that raised the shared database's version would lock his real Lampas out. So it starts empty.
- **Two arrivals.** A second landing story, after the journey (.5). No code; one more full run and landing. **Nothing** is free.

## 6. When not to use it

- One or two stories: the landing story costs more than it saves. Bugs: they go to main at once.
- An epic whose first story is useful alone: land that one on main, then branch.
- Septuagint data, and tutor instructions that must be tried live (section 1).
- More than about a dozen stories, or three days: land what is there and cut a new branch.

## 7. The trial on Lampas History

At 15:05Z on 23 December .1 is on main, .2 is queued for it, and .15 and .16 are being built for it. The branch is cut once
`steps-land` and those three have landed. **On it: .3 to .12, ten stories.** One claimed sooner goes to main. The Mayor pushes
the branch, runs `mw path set <id> branch=epic/mw-fi2wq9i` on each, and files the landing story, which the demo (.13) waits on.

| | Hours |
|-|-|
| Story 1, claim to landing | 4.4, of them 3.2 queued |
| Story 2, claim to 15:05Z | 6.7, still queued |
| Ten in a row at story 1's pace | 44 |
| Ten with `steps-land` alone, estimated | 31 |
| Ten with quick tests too, estimated | 17 |

Estimated at 2.7 hours a step (the rig's median session), or 1.25 with quick tests (a guess), and 4 for the landing. The
real ones come from each story's `claimed_at` and close time.

- **It worked:** all ten on main within 24 hours of the first claim, with no more bugs a story than stories 1 and 2 had.
- **It did not:** over 40 hours, or the full run red twice. Then land what is good and set the rest back to main.

## The build stories

`mw file docs/epic-branch.plan.json --parent mw-svhwiaj` files them held: `steps-land` (M), `own-slot` (S), `steps-reached` (S),
`landing-whole` (S), `level` (M), `preview` (M, only on his A). The third and fourth also wait on mw-svhwiaj.3: add it by hand.
