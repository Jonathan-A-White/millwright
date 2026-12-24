Feature: mw doctor
  mw doctor works a table of checks, each its own probe (read-only), cure (run
  only when the probe says faulty and the damper allows it), damper (a
  minimum wait between cures and a cap on how many one fault episode may
  spend) and way back. Every run logs one dated line per check on this host.
  It leaves with 0 when every check is ok or cured, and 6 when any check is
  left faulty and uncured — damped, or its cure failed. --dry-run prints what
  a faulty check would do and changes nothing.

  Scenario: A check whose probe is ok is logged ok and cures nothing
    Given a doctor check "widget" whose probe says ok
    When mw doctor runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "widget ok"
    And the check "widget" was not cured

  Scenario: A faulty check is cured once, its way back logged beside it
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget"'s way back is "realign it by hand"
    When mw doctor runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "widget cured misaligned"
    And the doctor log holds "realign it by hand"
    And the check "widget" was cured 1 time

  Scenario: The same fault within the damper's wait is damped, not cured
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget"'s damper is 10 minutes, cap 3
    When mw doctor runs
    And 5 minutes go by
    And mw doctor runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "widget damped"
    And the check "widget" was cured 1 time

  Scenario: A check cured to its cap is damped until the probe says ok, then cured again
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget"'s damper is 1 minute, cap 2
    When mw doctor runs
    And 1 hour goes by
    And mw doctor runs
    And 1 hour goes by
    Then the check "widget" was cured 2 times
    When mw doctor runs
    Then mw doctor leaves with the status 6
    And the check "widget" was cured 2 times
    When the check "widget"'s probe says ok
    And mw doctor runs
    And the check "widget"'s probe says faulty "misaligned" again
    And mw doctor runs
    Then the check "widget" was cured 3 times

  Scenario: A quiet check damped only by the wait after a good cure is logged and wakes nobody
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget" is quiet while its good cure cools
    And the check "widget"'s damper is 10 minutes, cap 3
    When mw doctor runs
    And 5 minutes go by
    And mw doctor runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "widget damped"
    And the check "widget" was cured 1 time

  Scenario: A quiet check whose cap is spent still leaves the fault exit
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget" is quiet while its good cure cools
    And the check "widget"'s damper is 1 minute, cap 2
    When mw doctor runs
    And 1 hour goes by
    And mw doctor runs
    And 1 hour goes by
    And mw doctor runs
    Then mw doctor leaves with the status 6
    And the check "widget" was cured 2 times

  Scenario: A quiet check whose cure failed still leaves the fault exit inside the wait
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget" is quiet while its good cure cools
    And the check "widget"'s cure fails, saying "no wrench found"
    And the check "widget"'s damper is 10 minutes, cap 3
    When mw doctor runs
    And 5 minutes go by
    And mw doctor runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "widget damped"
    And the check "widget" was cured 1 time

  Scenario: A cure that fails is logged and leaves the fault exit
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget"'s cure fails, saying "no wrench found"
    When mw doctor runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "widget cure-failed no wrench found"

  Scenario: --dry-run names the check, the cure and the way back, and changes nothing
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget"'s way back is "realign it by hand"
    When mw doctor runs dry
    Then mw doctor leaves with the status 0
    And mw doctor printed "widget"
    And mw doctor printed "misaligned"
    And mw doctor printed "realign it by hand"
    And the doctor log is empty
    And the check "widget" was not cured

  Scenario: A check that cannot tell writes a note naming the verdict, the reason and its last log lines
    Given a doctor check "widget" whose probe cannot tell "no reading"
    When mw doctor runs
    Then mw doctor leaves with the status 0
    And the note "doctor.laptop.widget" holds "cannot-tell"
    And the note "doctor.laptop.widget" holds "no reading"
    And the note "doctor.laptop.widget" holds "widget cannot-tell no reading"

  Scenario: A cannot-tell verdict repeated with the same reason is said once
    Given a doctor check "widget" whose probe cannot tell "no reading"
    When mw doctor runs
    Then the doctor log holds exactly 1 line
    When mw doctor runs
    And mw doctor runs
    Then the doctor log holds exactly 1 line
    And the note "doctor.laptop.widget" holds "cannot-tell"
    When the check "widget"'s probe cannot tell "a different reason" again
    And mw doctor runs
    Then the doctor log holds exactly 2 lines
    When the check "widget"'s probe says ok
    And mw doctor runs
    Then the note "doctor.laptop.widget" does not exist

  Scenario: A cure that fails once leaves no note, but failing again writes one
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget"'s damper is 1 minute, cap 3
    And the check "widget"'s cure fails, saying "no wrench found"
    When mw doctor runs
    Then the note "doctor.laptop.widget" does not exist
    When 1 minute goes by
    And mw doctor runs
    Then the note "doctor.laptop.widget" holds "cure-failed"
    And the note "doctor.laptop.widget" holds "no wrench found"

  Scenario: A check back to ok clears its note
    Given a doctor check "widget" whose probe cannot tell "no reading"
    When mw doctor runs
    Then the note "doctor.laptop.widget" holds "cannot-tell"
    When the check "widget"'s probe says ok
    And mw doctor runs
    Then the note "doctor.laptop.widget" does not exist

  Scenario: A notes port that fails does not change the exit status
    Given a doctor check "widget" whose probe says faulty "misaligned"
    And the check "widget"'s damper is 1 minute, cap 1
    And the notes port fails, saying "kv unavailable"
    When mw doctor runs
    And 1 minute goes by
    And mw doctor runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "note-failed"
    And the doctor log holds "kv unavailable"

  Scenario: The real daemon-reload check cures with systemctl --user daemon-reload
    Given a fake systemctl that says "mw-dispatch.service" needs a reload
    When mw doctor's daemon-reload check runs for real
    Then mw doctor leaves with the status 0
    And systemctl was run with "--user daemon-reload"
    And the doctor log holds "daemon-reload cured"

  Scenario: The real wifi check waits five minutes, then bounces the network with netsh, damped after 30 minutes and capped at 3
    Given a fake netsh reporting the network "Whitehouse"
    And a fake powershell that exists
    And the internet is unreachable
    When mw doctor's wifi check runs
    Then the doctor log holds "wifi cannot-tell faulty (waiting 5m)"
    And netsh was not run
    When 5 minutes go by
    And mw doctor's wifi check runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "wifi cured internet unreachable since"
    And the doctor log holds "netsh wlan connect name=Whitehouse"
    And netsh was run with "wlan connect name=Whitehouse" 1 time
    When mw doctor's wifi check runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "wifi damped"
    And netsh was run with "wlan connect name=Whitehouse" 1 time
    When 30 minutes go by
    And mw doctor's wifi check runs
    Then netsh was run with "wlan connect name=Whitehouse" 2 times
    When 30 minutes go by
    And mw doctor's wifi check runs
    Then netsh was run with "wlan connect name=Whitehouse" 3 times
    When 30 minutes go by
    And mw doctor's wifi check runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "wifi damped"
    And netsh was run with "wlan connect name=Whitehouse" 3 times

  Scenario: The real vault-dirty check commits a modified run file by its exact path, the log line naming the commit to revert
    Given a vault with a modified tracked file "runs/mw-gq6.11/result.json"
    When mw doctor's vault-dirty check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "vault-dirty cured"
    And the doctor log holds a way back naming the commit it made

  Scenario: The real timers check starts an enabled timer that is inactive with systemctl --user start, the way back naming it
    Given a fake systemctl reporting the timer "mw-dispatch.timer" enabled and inactive
    When mw doctor's timers check runs for real
    Then mw doctor leaves with the status 0
    And systemctl was run with "--user start mw-dispatch.timer"
    And the doctor log holds "timers cured"
    And the doctor log holds "systemctl --user stop mw-dispatch.timer"

  Scenario: The real beads-size check past its budget has no cure, and writes a note once damped
    Given a vault whose .beads is 200 bytes, past a 100 byte budget
    When mw doctor's beads-size check runs for real
    Then mw doctor leaves with the status 6
    And the doctor log holds "beads-size cure-failed no cure"
    And the doctor log holds "repacks itself"
    And the doctor log holds "GC"
    And the note "doctor.laptop.beads-size" does not exist
    When mw doctor's beads-size check runs for real
    Then mw doctor leaves with the status 6
    And the doctor log holds "beads-size damped"
    And the note "doctor.laptop.beads-size" holds "damped"
    And the note "doctor.laptop.beads-size" holds "200"
    And the note "doctor.laptop.beads-size" holds "100"

  Scenario: The real beads-stores check with both stores has no cure, and writes a note once damped
    Given a vault holding both .beads/dolt and .beads/embeddeddolt
    When mw doctor's beads-stores check runs for real
    Then mw doctor leaves with the status 6
    And the doctor log holds "beads-stores cure-failed"
    And the doctor log holds "embeddeddolt"
    And the doctor log holds "beads.env"
    And the note "doctor.laptop.beads-stores" does not exist
    When mw doctor's beads-stores check runs for real
    Then mw doctor leaves with the status 6
    And the doctor log holds "beads-stores damped"
    And the note "doctor.laptop.beads-stores" holds "damped"
    And the note "doctor.laptop.beads-stores" holds "embeddeddolt"

  Scenario: The real mayor-gone check with no .mayor-acting is cannot-tell, and mayor-up never runs
    Given a vault with no .mayor-acting
    When mw doctor's mayor-gone check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "mayor-gone cannot-tell"
    And the doctor log holds ".mayor-acting"
    And mayor-up was not run

  Scenario: The real mayor-gone check whose window is open with a live process is ok
    Given a vault whose .mayor-acting names the window "mayor-2026-09-23-39"
    And a stand-in tmux listing that window with a live claude process
    And a stand-in bin/mayor-up in that vault that starts a Mayor in window "@7"
    When mw doctor's mayor-gone check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "mayor-gone ok"
    And mayor-up was not run

  Scenario: The real mayor-gone check whose window is gone runs mayor-up, the way back naming the window it started
    Given a vault whose .mayor-acting names the window "mayor-2026-09-23-39"
    And a stand-in tmux with no window open
    And a stand-in bin/mayor-up in that vault that starts a Mayor in window "@7"
    When mw doctor's mayor-gone check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "mayor-gone cured"
    And the doctor log holds "tmux kill-window -t '@7'"
    And mayor-up was run 1 time

  Scenario: The same mayor-gone fault within 30 minutes is damped, and mayor-up is not run again
    Given a vault whose .mayor-acting names the window "mayor-2026-09-23-39"
    And a stand-in tmux with no window open
    And a stand-in bin/mayor-up in that vault that starts a Mayor in window "@7"
    When mw doctor's mayor-gone check runs for real
    And 10 minutes go by
    And mw doctor's mayor-gone check runs for real
    Then mw doctor leaves with the status 6
    And the doctor log holds "mayor-gone damped"
    And mayor-up was run 1 time

  Scenario: mayor-up failing twice writes the check's own note and spends no third cure in the episode
    Given a vault whose .mayor-acting names the window "mayor-2026-09-23-39"
    And a stand-in tmux with no window open
    And a stand-in bin/mayor-up in that vault that always exits 4, saying "cannot: no live Mayor could be started"
    When mw doctor's mayor-gone check runs for real
    And 30 minutes go by
    And mw doctor's mayor-gone check runs for real
    Then mw doctor leaves with the status 6
    And the note "doctor.laptop.mayor-gone" holds "cure-failed"
    And mayor-up was run 2 times
    When 30 minutes go by
    And mw doctor's mayor-gone check runs for real
    Then mayor-up was run 2 times

  Scenario: bin/mayor-up missing is cannot-tell, and nothing runs
    Given a vault whose .mayor-acting names the window "mayor-2026-09-23-39"
    And a stand-in tmux with no window open
    When mw doctor's mayor-gone check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "mayor-gone cannot-tell"
    And the doctor log holds "bin/mayor-up"
    And mayor-up was not run

  Scenario: --dry-run on a faulty mayor-gone check prints the mayor-up line, and changes nothing
    Given a vault whose .mayor-acting names the window "mayor-2026-09-23-39"
    And a stand-in tmux with no window open
    And a stand-in bin/mayor-up in that vault that starts a Mayor in window "@7"
    When mw doctor runs dry
    Then mw doctor leaves with the status 0
    And mw doctor printed "bin/mayor-up"
    And mayor-up was not run
    And the doctor log is empty

  Scenario: The real postern-channel check on the home host whose config lacks the key sets it to direct, and names the key and the file
    Given the home host's config has no postern_channel
    When mw doctor's postern-channel check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "postern-channel cured"
    And mw doctor printed "postern_channel"
    And mw doctor printed "config.toml"

  Scenario: The real postern-channel check on the home host whose config says direct is ok
    Given the home host's config says postern_channel = "direct"
    When mw doctor's postern-channel check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "postern-channel ok"

  Scenario: The real postern-channel check on a host that is not home is ok whatever its config says
    Given a host that is not home whose config has no postern_channel
    When mw doctor's postern-channel check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "postern-channel ok"

  Scenario: The real tmp-leftovers check past its budget removes only the dead spool file and the stale claude session dir, leaving the live two and an unrelated file alone
    Given a fake host with a dead spool file "nbs-spool-dead" of 5000000 bytes
    And a fake host with a live spool file "nbs-spool-live" of 5000000 bytes
    And a fake host with a stale claude session dir "session-dead" of 5000000 bytes
    And a fake host with a live claude session dir "session-live" of 5000000 bytes
    And a fake host with an unrelated file "notes.txt" of 1000 bytes
    And the tmp-leftovers check's budget is 100 bytes
    When mw doctor's tmp-leftovers check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "tmp-leftovers cured"
    And the doctor log holds "10000000"
    And the tmp file "nbs-spool-dead" does not exist
    And the tmp file "nbs-spool-live" exists
    And the tmp file "claude-0/session-dead" does not exist
    And the tmp file "claude-0/session-live" exists
    And the tmp file "notes.txt" exists

  Scenario: The real tmp-leftovers check under its budget with only dead leftovers reports ok and removes nothing
    Given a fake host with a dead spool file "nbs-spool-dead" of 5000000 bytes
    And a fake host with an unrelated file "notes.txt" of 1000 bytes
    And the tmp-leftovers check's budget is 100000000 bytes
    When mw doctor's tmp-leftovers check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "tmp-leftovers ok"
    And the doctor log holds "5000000"
    And the tmp file "nbs-spool-dead" exists
    And the tmp file "notes.txt" exists

  Scenario: The real tmp-leftovers check whose go clean fails because a go process started meanwhile skips the cure, and does not alarm
    Given a fake host whose go-build cache of 5000000 bytes is cleaned by a go clean that exits 1 while a go process starts
    And the tmp-leftovers check's go-build budget is 100 bytes
    When mw doctor's tmp-leftovers check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log does not hold "cure-failed"
    And the note "doctor.laptop.tmp-leftovers" does not exist

  Scenario: The real tmp-leftovers check whose go clean fails with no go process live still reports cure-failed
    Given a fake host whose go-build cache of 5000000 bytes is cleaned by a go clean that exits 1 while a go process does not start
    And the tmp-leftovers check's go-build budget is 100 bytes
    When mw doctor's tmp-leftovers check runs for real
    Then mw doctor leaves with the status 6
    And the doctor log holds "tmp-leftovers cure-failed go clean -cache: exit status 1"

  Scenario: The real tmp-leftovers check with no /proc to read is cannot-tell, and writes a note
    Given a fake host with a dead spool file "nbs-spool-dead" of 5000000 bytes
    And a fake host with an unrelated file "notes.txt" of 1000 bytes
    And the fake host's /proc does not exist
    When mw doctor's tmp-leftovers check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "tmp-leftovers cannot-tell"
    And the note "doctor.laptop.tmp-leftovers" holds "cannot-tell"
    And the tmp file "nbs-spool-dead" exists
    And the tmp file "notes.txt" exists

  Scenario: The real root-disk-budget check is inert with no root_disk_budget_bytes set, and writes nothing
    Given the root-disk-budget check has no budget and the WSL root uses 500000000000 bytes
    When mw doctor's root-disk-budget check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "root-disk-budget ok n/a: no root_disk_budget_bytes set"
    And the doctor notes were written 0 times
    And the note "doctor.laptop.root-disk-budget" does not exist

  Scenario: The real root-disk-budget check past its budget minus margin writes one note to the Mayor, changes nothing, and stays quiet inside its damper
    Given the root-disk-budget check has a budget of 100000000000 bytes, a margin of 10000000000 bytes, and the WSL root uses 91000000000 bytes
    When mw doctor's root-disk-budget check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "root-disk-budget faulty the WSL root uses 91.0 GB of a 100.0 GB budget"
    And the doctor notes were written 1 time
    And the note "doctor.laptop.root-disk-budget" holds "the WSL root uses 91.0 GB of a 100.0 GB budget"
    And the note "doctor.laptop.root-disk-budget" holds "Optimize-VHD"
    When 1 hour goes by
    And mw doctor's root-disk-budget check runs for real
    Then mw doctor leaves with the status 6
    And the doctor log holds "root-disk-budget damped"
    And the doctor notes were written 1 time

  Scenario: The real root-disk-budget check under its budget minus margin is ok and writes nothing
    Given the root-disk-budget check has a budget of 100000000000 bytes, a margin of 10000000000 bytes, and the WSL root uses 60000000000 bytes
    When mw doctor's root-disk-budget check runs for real
    Then mw doctor leaves with the status 0
    And the doctor log holds "root-disk-budget ok the WSL root uses 60.0 GB of a 100.0 GB budget"
    And the doctor notes were written 0 times

  Scenario: The real boost-reach check says nothing when the Boost has been silent for 29 minutes
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    And the Boost does not answer ssh
    When mw doctor's boost-reach check runs
    And 29 minutes go by
    And mw doctor's boost-reach check runs
    Then mw doctor leaves with the status 0
    And no boost-reach alarm was sent

  Scenario: The real boost-reach check alarms once when the Boost has been silent for 31 minutes, and not again
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    And the Boost does not answer ssh
    When mw doctor's boost-reach check runs
    And 31 minutes go by
    And mw doctor's boost-reach check runs
    Then exactly 1 boost-reach alarm was sent
    And the boost-reach alarm says "The desktop (Boost) has not answered ssh since 2026-09-23 12:00 UTC"
    And the boost-reach alarm says "wsl --shutdown (mw-6ww.60)"
    When 5 minutes go by
    And mw doctor's boost-reach check runs
    And 5 minutes go by
    And mw doctor's boost-reach check runs
    Then exactly 1 boost-reach alarm was sent

  Scenario: The real boost-reach check alarms once when the Boost answers again after an alarm, and forgets
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    And the Boost does not answer ssh
    When mw doctor's boost-reach check runs
    And 31 minutes go by
    And mw doctor's boost-reach check runs
    And 10 minutes go by
    And the Boost answers ssh
    And mw doctor's boost-reach check runs
    Then exactly 2 boost-reach alarms were sent
    And the boost-reach alarm says "The desktop (Boost) answers again (down 2026-09-23 12:00 to 2026-09-23 12:41 UTC)"
    And the boost-reach check keeps nothing
    When 5 minutes go by
    And mw doctor's boost-reach check runs
    Then exactly 2 boost-reach alarms were sent

  Scenario: The real boost-reach check forgets a short outage without an alarm when the Boost answers again
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    And the Boost does not answer ssh
    When mw doctor's boost-reach check runs
    And 10 minutes go by
    And the Boost answers ssh
    And mw doctor's boost-reach check runs
    Then no boost-reach alarm was sent
    And the boost-reach check keeps nothing

  Scenario: The real boost-reach check records nothing and alarms nothing while the home's wg hub check is faulty
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    And the Boost does not answer ssh
    And the home's wg hub check is faulty
    When mw doctor's boost-reach check runs
    And 45 minutes go by
    And mw doctor's boost-reach check runs
    Then mw doctor leaves with the status 0
    And no boost-reach alarm was sent
    And the boost-reach check keeps nothing

  Scenario: The real boost-reach check on the Boost itself is n/a
    Given the boost-reach check run on the Boost itself, reaching the other by "ssh laptop"
    And the Boost does not answer ssh
    When mw doctor's boost-reach check runs
    And 45 minutes go by
    And mw doctor's boost-reach check runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "boost-reach ok n/a"
    And no boost-reach alarm was sent
    And the boost-reach check keeps nothing

  Scenario: The real boost-reach check with no hands_hosts entry for the Boost is n/a
    Given the home host's boost-reach check, with no hands_hosts entry for the Boost
    And the Boost does not answer ssh
    When mw doctor's boost-reach check runs
    And 45 minutes go by
    And mw doctor's boost-reach check runs
    Then the doctor log holds "boost-reach ok n/a"
    And no boost-reach alarm was sent
    And the boost-reach check keeps nothing

  Scenario: The real boost-reach check probes with BatchMode and a ten second connect timeout, writing and removing one small file
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    When mw doctor's boost-reach check runs
    Then the boost-reach probe ran "ssh desktop -o BatchMode=yes -o ConnectTimeout=10 -o ServerAliveInterval=15 -o ServerAliveCountMax=3 mkdir -p ~/.local/state/mw-doctor && touch ~/.local/state/mw-doctor/reach-probe && rm -f ~/.local/state/mw-doctor/reach-probe || exit 73"

  Scenario: The real boost-reach check raises nothing when the Boost answers ssh and writes its disk
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    When mw doctor's boost-reach check runs
    And 31 minutes go by
    And mw doctor's boost-reach check runs
    And 31 minutes go by
    And mw doctor's boost-reach check runs
    Then mw doctor leaves with the status 0
    And no boost-reach alarm was sent
    And the boost-reach check keeps nothing

  Scenario: The real boost-reach check says nothing when the Boost has answered ssh but not written its disk for 29 minutes
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    And the Boost answers ssh but cannot write its disk
    When mw doctor's boost-reach check runs
    And 29 minutes go by
    And mw doctor's boost-reach check runs
    Then mw doctor leaves with the status 0
    And no boost-reach alarm was sent

  Scenario: The real boost-reach check alarms once, saying so, when the Boost answers ssh but cannot write its disk for 31 minutes
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    And the Boost answers ssh but cannot write its disk
    When mw doctor's boost-reach check runs
    And 31 minutes go by
    And mw doctor's boost-reach check runs
    Then exactly 1 boost-reach alarm was sent
    And the boost-reach alarm says "The desktop (Boost) answers ssh but cannot write its disk since 2026-09-23 12:00 UTC"
    And the boost-reach alarm says "look at its screen; run wsl --shutdown (mw-6ww.60)"
    When 5 minutes go by
    And mw doctor's boost-reach check runs
    Then exactly 1 boost-reach alarm was sent

  Scenario: The real boost-reach check alarms once when the Boost writes its disk again after a cannot-write alarm, and forgets
    Given the home host's boost-reach check, reaching the Boost by "ssh desktop"
    And the Boost answers ssh but cannot write its disk
    When mw doctor's boost-reach check runs
    And 31 minutes go by
    And mw doctor's boost-reach check runs
    And 10 minutes go by
    And the Boost answers ssh
    And mw doctor's boost-reach check runs
    Then exactly 2 boost-reach alarms were sent
    And the boost-reach alarm says "The desktop (Boost) answers again (down 2026-09-23 12:00 to 2026-09-23 12:41 UTC)"
    And the boost-reach check keeps nothing

  Scenario: The real boost-asleep check on the home host is faulty when the Boost has been silent past the host-silence threshold, and names it
    Given the home host's boost-asleep check, the desktop having last synced 49 hours ago
    When mw doctor's boost-asleep check runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "boost-asleep cure-failed desktop silent 49h00m (threshold 2h)"
    And mw doctor printed "desktop silent 49h00m (threshold 2h)"

  Scenario: The real boost-asleep check on the home host is ok when the Boost last synced within the threshold
    Given the home host's boost-asleep check, the desktop having last synced 1 hour ago
    When mw doctor's boost-asleep check runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "boost-asleep ok desktop silent 1h00m"
    And mw doctor printed "boost-asleep: ok (desktop silent 1h00m (threshold 2h))"

  Scenario: The real age-key check on the home with no age key is faulty, has no cure, and names the key file
    Given the home host's vault keeps secrets and it holds no age key
    When mw doctor's age-key check runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "age-key cure-failed no cure"
    And mw doctor printed "no age key at"
    And mw doctor printed "age.key"

  Scenario: The real age-key check on the home whose age key is not mode 600 is faulty, naming the mode
    Given the home host's vault keeps secrets and its age key is mode 644
    When mw doctor's age-key check runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "age-key cure-failed no cure"
    And mw doctor printed "mode 644, not 600"
    And mw doctor printed "chmod 600"

  Scenario: The real age-key check on a host that is not home holding an age key is faulty: the key lives on the home only
    Given a host that is not home holding an age key of mode 600
    When mw doctor's age-key check runs
    Then mw doctor leaves with the status 6
    And the doctor log holds "age-key cure-failed no cure"
    And mw doctor printed "which is not home"

  Scenario: The real age-key check on the home whose age key is mode 600 is ok
    Given the home host's vault keeps secrets and its age key is mode 600
    When mw doctor's age-key check runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "age-key ok"

  Scenario: The real age-key check on a host that is not home and holds no age key is ok
    Given a host that is not home holding no age key
    When mw doctor's age-key check runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "age-key ok"

  Scenario: The real age-key check on the home of a vault that keeps no secrets yet is ok without a key
    Given the home host's vault keeps no secrets and it holds no age key
    When mw doctor's age-key check runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "age-key ok n/a: the vault keeps no secrets"

  Scenario: The real vault-gitignore check on a vault whose .gitignore lacks a line of the template's names it and cures it by adding it (mw-gq6.1689)
    Given a vault whose .gitignore is the template's without the line "runs/*/heartbeat-*.log"
    When mw doctor's vault-gitignore check runs
    Then mw doctor printed "runs/*/heartbeat-*.log"
    And the doctor log holds "vault-gitignore cured"
    And the vault's .gitignore holds the line "runs/*/heartbeat-*.log"

  Scenario: The real vault-gitignore check on a vault that committed a run's check file before its .gitignore named it untracks the file and keeps it on disk (mw-gq6.1692)
    Given a git vault that committed "runs/mw-gq6.1/check-1-gate.out" before its .gitignore named it
    When mw doctor's vault-gitignore check runs
    Then mw doctor printed "runs/*/check-*"
    And the doctor log holds "vault-gitignore cured"
    And git tracks nothing the vault's .gitignore names
    And the file "runs/mw-gq6.1/check-1-gate.out" is still in the vault

  Scenario: The real vault-gitignore check on a vault whose .gitignore holds every line of the template's is ok
    Given a vault whose .gitignore is the template's
    When mw doctor's vault-gitignore check runs
    Then mw doctor leaves with the status 0
    And the doctor log holds "vault-gitignore ok"

  Scenario: The real boost-config check on the home whose [tests] has a line the vault's hosts/boost-config.toml lacks cures it by exporting and committing that file
    Given the home host's config.toml for boost-config holding:
      """
      [tests]
      millwright = "make test"
      argus = "npm test"
      """
    And the vault's hosts/boost-config.toml for boost-config holding:
      """
      [tests]
      millwright = "make test"
      """
    When mw doctor's boost-config check runs on the home
    Then mw doctor leaves with the status 0
    And the doctor log holds "boost-config cured"
    And the vault's hosts/boost-config.toml was committed by that path alone
    And the vault's hosts/boost-config.toml for boost-config holds "argus = "

  Scenario: The real boost-config check on the home whose cure cannot commit fails, saying why
    Given the home host's config.toml for boost-config holding:
      """
      [tests]
      argus = "npm test"
      """
    And the vault's hosts/boost-config.toml for boost-config holding:
      """
      [tests]
      """
    And the vault will not commit
    When mw doctor's boost-config check runs on the home
    Then mw doctor leaves with the status 6
    And the doctor log holds "boost-config cure-failed mw config export-boost failed"
    And mw doctor printed "not committed"

  Scenario: The real boost-config check on the home whose [changed_specs] line differs from the vault's is faulty, naming the rig
    Given the home host's config.toml for boost-config holding:
      """
      [tests]
      lampas = "npm test"

      [changed_specs]
      lampas = "npx playwright test --project=shots {specs}"
      """
    And the vault's hosts/boost-config.toml for boost-config holding:
      """
      [tests]
      lampas = "npm test"

      [changed_specs]
      lampas = "npx playwright test {specs}"
      """
    When mw doctor's boost-config check runs on the home
    Then mw doctor leaves with the status 0
    And the doctor log holds "boost-config cured"
    And the doctor log holds "[changed_specs] lampas: differs"

  Scenario: The real boost-config check on the home with no hosts/boost-config.toml in the vault is faulty
    Given the home host's config.toml for boost-config holding:
      """
      [tests]
      argus = "npm test"
      """
    When mw doctor's boost-config check runs on the home
    Then mw doctor leaves with the status 0
    And the doctor log holds "boost-config cured"
    And the doctor log holds "no hosts/boost-config.toml"

  Scenario: The real boost-config check on the home whose tables are level with the vault's is ok, whatever else either file holds
    Given the home host's config.toml for boost-config holding:
      """
      cap = 2

      [tests]
      argus = "npm test"

      [after_landing]
      millwright = "make build"
      lampas = "npm run deploy"

      [heavy_net]
      postern = true
      """
    And the vault's hosts/boost-config.toml for boost-config holding:
      """
      # copied from the home
      [tests]
      argus = 'npm test'

      [changed_specs]

      [after_landing]
      millwright = "make build"
      """
    When mw doctor's boost-config check runs on the home
    Then mw doctor leaves with the status 0
    And the doctor log holds "boost-config ok"

  Scenario: The real boost-config check on a host that is not home is ok when it only lacks a line the vault holds, as mw sync appends it
    Given the home host's config.toml for boost-config holding:
      """
      [tests]
      argus = "npm test"
      """
    And the vault's hosts/boost-config.toml for boost-config holding:
      """
      [tests]
      argus = "npm test"
      lampas = "npm test"
      """
    When mw doctor's boost-config check runs on a host that is not home
    Then mw doctor leaves with the status 0
    And the doctor log holds "boost-config ok"

  Scenario: The real boost-config check on a host that is not home cures a [tests] line that differs from the vault's with mw config set
    Given the home host's config.toml for boost-config holding:
      """
      [tests]
      millwright = "make test"
      """
    And the vault's hosts/boost-config.toml for boost-config holding:
      """
      [tests]
      millwright = "make test && scripts/check-codemap.sh"
      """
    When mw doctor's boost-config check runs on a host that is not home
    Then mw doctor leaves with the status 0
    And the doctor log holds "boost-config cured"
    And mw doctor printed "tests.millwright: here"
    And the home host's config.toml for boost-config holds "make test && scripts/check-codemap.sh"

  Scenario: The real boost-config check on a host that is not home leaves a differing [test_parts.<rig>] table to a person
    Given the home host's config.toml for boost-config holding:
      """
      [test_parts.lampas]
      "install" = "npm ci"
      """
    And the vault's hosts/boost-config.toml for boost-config holding:
      """
      [test_parts.lampas]
      "install" = "npm install"
      """
    When mw doctor's boost-config check runs on a host that is not home
    Then mw doctor leaves with the status 6
    And the doctor log holds "boost-config cure-failed no cure"
    And mw doctor printed "test_parts.lampas"

  Scenario: The real boost-config check on a host that is not home leaves a differing [shadow_parts.<rig>] table to a person
    Given the home host's config.toml for boost-config holding:
      """
      [shadow_parts.lampas]
      "install" = "npm ci"
      """
    And the vault's hosts/boost-config.toml for boost-config holding:
      """
      [shadow_parts.lampas]
      "install" = "npm install"
      """
    When mw doctor's boost-config check runs on a host that is not home
    Then mw doctor leaves with the status 6
    And the doctor log holds "boost-config cure-failed no cure"
    And mw doctor printed "shadow_parts.lampas"

  Scenario: The real boost-config check on a host that is not home is ok when every line it holds is level with the vault's
    Given the home host's config.toml for boost-config holding:
      """
      [tests]
      millwright = "make test && scripts/check-codemap.sh"

      [test_parts.lampas]
      "install" = "npm ci"
      """
    And the vault's hosts/boost-config.toml for boost-config holding:
      """
      [tests]
      millwright = 'make test && scripts/check-codemap.sh'
      argus = "npm test"

      [test_parts.lampas]
      "install" = "npm ci"
      """
    When mw doctor's boost-config check runs on a host that is not home
    Then mw doctor leaves with the status 0
    And the doctor log holds "boost-config ok"
