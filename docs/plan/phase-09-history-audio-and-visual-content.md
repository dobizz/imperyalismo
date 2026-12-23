# Phase 9: History, audio and visual content

Replace test data with sourced history and improve the look and sound.

**Phase is done when:** All 24 nations are playable with sourced content, and nothing is missing a license.

## P9-01: Nation data

- [x] Done
- **Depends on:** P0-05, P3-10
- **Files:** `content/nations`
- **Do:** Write 24 nations with period name, ruler, capital, provinces, culture and sources. Work in batches of four.
- **Verify:** The validator requires sources; a second person or agent checks each claim against them.

## P9-02: Minor nation data

- [ ] Done
- **Depends on:** P9-01, P6-09
- **Files:** `content/nations`
- **Do:** Write at least 40 minor nations with sources, including those listed in world-and-history.md.
- **Verify:** Every province has an owner or a named people living there.

## P9-03: Event engine

- [x] Done
- **Depends on:** P2-05, P6-01, P2-15
- **Files:** `server/internal/sim/events`, `server/internal/sim/calendar`, `server/internal/sim/state`, `server/internal/content`, `proto`
- **Do:** Date windows, conditions, choices, timeouts and effects from data.
- **Verify:** An event with a missing actor never fires; an unanswered choice takes its default.

## P9-04: Event content

- [ ] Done
- **Depends on:** P9-03, P9-01, P6-11
- **Files:** `content/events`
- **Do:** Write the listed events with sources. Work in batches of five.
- **Verify:** Each event has a test that triggers it and one that prevents it.

## P9-05: Encyclopedia

- [ ] Done
- **Depends on:** P9-01, P6-11
- **Files:** `web/src/features/encyclopedia`
- **Do:** Searchable pages for goods, nations, technologies and events with sources.
- **Verify:** Every name shown in the game opens its page.

## P9-06: Map and unit art

- [ ] Done
- **Depends on:** P3-13
- **Files:** `web/public/assets`
- **Do:** Replace placeholders with one consistent original style.
- **Verify:** No code changes; manifest and license tests pass; first load stays under 10 MB.

## P9-07: Music and sound

- [ ] Done
- **Depends on:** P3-15
- **Files:** `web/public/assets/audio`
- **Do:** Regional music and clearer effects.
- **Verify:** Loudness is consistent and licenses are recorded.

## P9-08: Accessibility and language

- [ ] Done
- **Depends on:** P4-12, P5-11, P6-14
- **Files:** `web/src`
- **Do:** Keyboard use, colour-blind safe nation colours, scalable text, and text in translation files.
- **Verify:** Automated checks pass; a pseudo-language build shows no untranslated text.

## P9-09: Expert history review

- [ ] Done
- **Depends on:** P9-02, P9-04
- **Files:** `docs/reviews`
- **Do:** Have qualified readers review text on colonised peoples, slavery and religion.
- **Verify:** Each comment has a recorded resolution.
