Feature: mw stuck reads a written hold however the Mayor wrote it
  A held bead with a live bead waiting behind it and no written reason is a
  stuck root. A comment opening "HELD" followed by a colon or a space is a
  written reason, in any case: "HELD: waits", "HELD by the Mayor 921: waits",
  "Held by Mayor 891". The sleep pass's old-holds line for the bead carries
  that comment's first line as its reason (mw-gq6.1379).

  Scenario: A hold written "HELD by the Mayor 921:" is a written reason
    Given a held bead "mw-s.1" whose only comment is "HELD by the Mayor 921: waits for the new rig"
    And a live bead "mw-s.2" that waits behind "mw-s.1"
    When mw stuck looks
    Then mw stuck lists no root
    And the sleep pass's old-holds line for "mw-s.1" has the reason "HELD by the Mayor 921: waits for the new rig"

  Scenario: A held bead with no hold comment is still a stuck root
    Given a held bead "mw-s.1" whose only comment is "The story was HELD: by accident"
    And a live bead "mw-s.2" that waits behind "mw-s.1"
    When mw stuck looks
    Then mw stuck lists the root "mw-s.1"
    And the sleep pass's old-holds line for "mw-s.1" has the reason "no reason on the bead"

  Scenario: mw stuck --dampers counts a bead once and gathers its hands steps on one line
    A bead that is a queued demo and the subject of a card is one bead of his
    review queue, so one line; a bead with two hands steps unrun is one line
    that names both step ids (mw-gq6.2061).
    Given a queued demo "mw-tmsafpc.8"
    And a card open on "mw-tmsafpc.8"
    And a bead "mw-h.1" with the unrun hands steps "h1" and "h2"
    And a queued demo "mw-d.1"
    When mw stuck --dampers looks with a review queue limit of 2
    Then his review queue counts 3 beads
    And mw stuck --dampers lists "mw-tmsafpc.8" on one line, "card, demo"
    And mw stuck --dampers lists "mw-h.1" on one line, "hands steps h1 h2"
    And mw stuck --dampers names "mw-tmsafpc.8" once
