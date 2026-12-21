Feature: mw doctor unit-failed
  When a unit ends in failure, systemd starts contrib/systemd/mw-unit-failed@.service,
  which runs `mw doctor unit-failed <unit>`. A unit a timer runs fails now and then and
  is clean on its next run, so the Mayor is told of the second failure in a row, not
  the first: the first is recorded, with the end of the unit's journal; a second with no
  clean run between them is mailed to the Mayor naming both, with the count and the
  command that prints the unit's log, not the log; a clean run in between starts the count again. After that mail a unit that goes on
  failing with no clean run is not mailed again for 24 hours, and then once a day. A unit no timer runs (a oneshot
  started by hand) is mailed at its first failure.

  Scenario: A timer unit failing once is recorded and no mail is sent
    Given the unit "mw-dispatch.service" is run by a timer
    When the unit "mw-dispatch.service" fails
    Then no mail was sent to the Mayor
    And one failure of "mw-dispatch.service" is recorded

  Scenario: A timer unit failing twice in a row is mailed once, naming both
    Given the unit "mw-dispatch.service" is run by a timer
    And the unit "mw-dispatch.service" failed with the journal "first run: bd sync exited 1"
    When the unit "mw-dispatch.service" fails with the journal "second run: bd sync exited 1"
    Then one mail was sent to the Mayor
    And the mail subject is "unit failed twice in a row: mw-dispatch.service on laptop"
    And the mail is from "doctor@laptop"
    And the mail body says "mw-dispatch.service failed 2 times in a row"
    And the mail body says "journalctl --user -u mw-dispatch.service -n 40 --no-pager"
    And the mail body does not say "first run: bd sync exited 1"
    And the mail body does not say "second run: bd sync exited 1"
    And the failure of "mw-dispatch.service" is recorded as mailed

  Scenario: A timer unit that goes on failing is mailed once, not on every second failure
    Given the unit "mw-dispatch.service" is run by a timer
    And the unit "mw-dispatch.service" failed with the journal "first run: bd sync exited 1"
    And the unit "mw-dispatch.service" failed with the journal "second run: bd sync exited 1"
    When the unit "mw-dispatch.service" fails with the journal "third run: bd sync exited 1"
    And the unit "mw-dispatch.service" fails with the journal "fourth run: bd sync exited 1"
    Then one mail was sent to the Mayor

  Scenario: Fail, pass, fail sends no mail
    Given the unit "mw-dispatch.service" is run by a timer
    And the unit "mw-dispatch.service" failed with the journal "first run: bd sync exited 1"
    And the unit "mw-dispatch.service" then ran clean
    When the unit "mw-dispatch.service" fails with the journal "third run: bd sync exited 1"
    Then no mail was sent to the Mayor
    And one failure of "mw-dispatch.service" is recorded
    And the recorded journal of "mw-dispatch.service" says "third run: bd sync exited 1"

  Scenario: A unit no timer runs is mailed at its first failure
    Given the unit "mw-view-follow.service" is run by no timer
    When the unit "mw-view-follow.service" fails with the journal "mw events follow: no ledger"
    Then one mail was sent to the Mayor
    And the mail subject is "unit failed: mw-view-follow.service on laptop"
    And the mail body says "mw events follow: no ledger"
    And no failure of "mw-view-follow.service" is recorded

  Scenario: Two units' failures are counted apart
    Given the unit "mw-dispatch.service" is run by a timer
    And the unit "mw-doctor.service" is run by a timer
    And the unit "mw-dispatch.service" failed with the journal "dispatch broke"
    When the unit "mw-doctor.service" fails with the journal "doctor broke"
    Then no mail was sent to the Mayor
    And one failure of "mw-doctor.service" is recorded
    And one failure of "mw-dispatch.service" is recorded

  Scenario: A timer unit's mail says why its second failed run failed, and prints that whole run
    Given the unit "mw-dispatch.service" is run by a timer
    And the unit "mw-dispatch.service" failed in the run "run-1" that printed:
      """
      starting
      sync cannot reach the host
      done with errors (see above)
      """
    When the unit "mw-dispatch.service" fails in the run "run-2" that printed a refusal as its 3rd line, then 100 more lines, then "done with errors (see above)"
    Then one mail was sent to the Mayor
    And the mail body says "Said why:"
    And the mail body says "REFUSED: the list shrank"
    And the mail body does not say "filler line 50"
    And the mail body does not say "sync cannot reach the host"
    And the mail body says "journalctl --user _SYSTEMD_INVOCATION_ID=run-2 --no-pager"
    And the mail body does not say "-n 40"

  Scenario: A unit no timer runs is mailed at its first failure with the line that says why
    Given the unit "mw-view-follow.service" is run by no timer
    When the unit "mw-view-follow.service" fails in the run "run-7" that printed a refusal as its 3rd line, then 100 more lines, then "done with errors (see above)"
    Then one mail was sent to the Mayor
    And the mail body says "Said why:"
    And the mail body says "REFUSED: the list shrank"
    And the mail body does not say "filler line 50"
    And the mail body says "journalctl --user _SYSTEMD_INVOCATION_ID=run-7 --no-pager"

  Scenario: A run that names no failure says so
    Given the unit "mw-view-follow.service" is run by no timer
    When the unit "mw-view-follow.service" fails in the run "run-8" that printed:
      """
      starting
      all quiet
      """
    Then one mail was sent to the Mayor
    And the mail body says "no line of that run names a failure"

  Scenario: Said why holds at most 5 lines of at most 200 characters
    Given the unit "mw-view-follow.service" is run by no timer
    When the unit "mw-view-follow.service" fails in a run that printed 8 error lines, the first 300 characters long
    Then one mail was sent to the Mayor
    And the mail's Said why part has 5 lines, none over 200 characters

  Scenario: A run whose journal cannot be read still mails, and says so
    Given the unit "mw-view-follow.service" is run by no timer
    And the failed run of the unit "mw-view-follow.service" cannot be read
    When the unit "mw-view-follow.service" fails with the journal "mw events follow: no ledger"
    Then one mail was sent to the Mayor
    And the mail body says "mw events follow: no ledger"
    And the mail body says "could not be read"
    And the mail body says "journalctl --user -u mw-view-follow.service -n 40 --no-pager"
