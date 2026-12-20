Feature: A digest he can answer
  The Monday digest lists at most five held questions, the hot rigs' first,
  and ends with where the rest are. A question a card was sent for on two
  digests with no answer is listed for the Mayor under a heading; mw changes
  no bead and decides nothing. A new weekly digest clears the card of an
  older one nobody answered (mw-gq6.2061).

  Scenario: Nine held questions across three rigs list five, the rig with the most open bugs first
    Given a rig "alpha" with 1 open bug and 3 questions held for Monday
    And a rig "beta" with 4 open bugs and 3 questions held for Monday
    And a rig "gamma" with 2 open bugs and 3 questions held for Monday
    And [digest] max_questions is 5
    When the weekly digest is sent
    Then the card lists 5 held questions, one line each
    And the first 3 questions listed are on rig "beta"
    And the card's last line is "+4 more: mw stuck --dampers"

  Scenario: With max_questions 0 the digest lists all nine as it did
    Given a rig "alpha" with 1 open bug and 3 questions held for Monday
    And a rig "beta" with 4 open bugs and 3 questions held for Monday
    And a rig "gamma" with 2 open bugs and 3 questions held for Monday
    And [digest] max_questions is 0
    When the weekly digest is sent
    Then the card lists 9 held questions, one line each
    And the card has no "more: mw stuck --dampers" line

  Scenario: A question unanswered on two digests is listed under the Mayor's heading and nothing is changed
    Given a bead "mw-q.1" a card was sent for on 2 digests with no answer
    And a bead "mw-q.2" a card was sent for on 1 digest with no answer
    And [digest] provisional_after is 2
    When the weekly digest is sent
    And mw stuck --dampers lists the questions
    Then the card lists "mw-q.1" under "twice unanswered: the Mayor may take it PROVISIONAL or lower it"
    And the card does not list "mw-q.2" at all
    And mw stuck --dampers lists "mw-q.1" under "twice unanswered: the Mayor may take it PROVISIONAL or lower it"
    And mw stuck --dampers does not list "mw-q.2" at all
    And no question bead's status, priority or comments changed

  Scenario: With provisional_after 0 the heading is not printed
    Given a bead "mw-q.1" a card was sent for on 2 digests with no answer
    And [digest] provisional_after is 0
    When the weekly digest is sent
    And mw stuck --dampers lists the questions
    Then the digest sends nothing, for it has nothing to say
    And mw stuck --dampers does not print "twice unanswered"

  Scenario: Sending a new digest clears the card of an older one nobody answered
    Given an older weekly digest "mw-d.old" of 2026-12-14 whose card has no ANSWER
    And an older weekly digest "mw-d.done" of 2026-12-07 whose card was answered
    And a demo "mw-demo.1" the Mayor verified for the digest
    When the weekly digest is sent
    Then the card of "mw-d.old" is cleared
    And "mw-d.old" has the comment "replaced by the weekly digest of 2026-12-21"
    And the card of "mw-d.done" is not touched
