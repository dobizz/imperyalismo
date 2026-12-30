# Balance suite

`make balance` lets bots play whole matches and says how often each nation and each path wins, and whether expansion without control pays. It prints tables, writes everything as JSON to `server/bin/balance.json` and `server/bin/expansion.json`, and ends with an error if a limit is broken. It needs no database. The code is in `server/internal/simulate` and `server/cmd/simulate`, because only code below `server/` can import the simulation.

| Command | What it does |
| --- | --- |
| `make balance BALANCE_SEED=90501` | 112 matches for nations and paths, and 24 for expansion. 3 to 4 hours with 8 cores. It can be stopped and goes on, see below |
| `make balance-short` | 12 and 4 matches, 15 to 30 minutes. They find only large faults, and the expansion test can fail by chance |
| `make balance BALANCE_LEVELS=medium` | All nations play at this level |
| `make simulate ARGS="-balance -levels medium,hard -matches 20"` | Mixed levels: the seats of a match have them in turn |
| `make simulate ARGS="-balance -levels hard,insane -one-level -matches 20"` | All nations of a match have the same level, from match to match in turn |
| `make simulate ARGS="-expansion -levels hard -matches 4"` | The expansion test with drawn nations |

`BALANCE_SEED`, `EXPANSION_SEED`, `BALANCE_MATCHES`, `EXPANSION_MATCHES` and `BALANCE_LEVELS` change what `make balance` does, and `BALANCE_PARALLEL` how many matches run at a time. The same flags and code always give the same results.

**A stopped run goes on.** Each match is in `server/bin/balance.jsonl` or `expansion.jsonl` as soon as it is over. The same command plays only the missing ones, and its results are those of a run without a stop. It refuses a file from other options, content or code: delete it, or name another one with `make balance BALANCE_NAME=-second`. `make simulate` has the flag `-results` for this. Choose the number of matches before you look at the results.

**How many matches it takes:** a limit is proven only if the whole 95% interval is on one side of it. For the limit of 45% for a path:

| Matches | Proven to be kept, if its part is at most | Proven to be broken, from | |
| --- | --- | --- | --- |
| 12 | 17% | 75% | `make balance-short`. Three equal paths prove nothing |
| 56 | 30% | 59% | The number until December 2026. Three equal paths prove nothing either |
| 112 | 36% | 54% | `make balance` |
| 200 | 38% | 52% | `make balance BALANCE_MATCHES=200` |

For a nation, which plays in two of three matches, no number that anybody would wait for proves that it is within 3 points: that takes at least 600 matches, even if the nation is exactly even. So look at the spread too.

**Trying other rules for the score** needs no new matches. The report has the `measures` of each nation, and bots do not look at the score, so what a match would have given with other weights can be worked out from it. Do that on other seeds than those of the final measurement.

## The matches

- 7 days, to the end, with 16 nations drawn by the seed from the 24.
- **All nations have the same level**, hard and insane in turn. With one level nobody wins because it plays better than the others. Easy and medium are left out because without a cause they start no war, so one of the three paths would hardly be open. Both levels are reported on their own too. The limits hold for all matches together.
- Bots play with the [leanings](../../docs/design/architecture.md#leanings) of their nations, as in the game.

## Definitions

They were written down before the measurement. Do not change them, nor the limits, to make a result look better.

- **Win rate of a nation:** its victories in percent of the matches in which it played. Even is 1 of 16, which is 6.25%. The limit is even ± 3 points, from [world-and-history.md](../../docs/design/world-and-history.md#choosing-a-nation). It is *broken* if the whole 95% interval is outside, *open* if only the rate is, and else *kept*.
- **Path of a winner:** the category of the [score](../../docs/design/gameplay.md#score), economy, diplomacy or military, in which it has the most points more than the average nation of its match. That is what brought it to the first place: points that everybody has decide nothing. No path may have more than 45% of the victories. With fewer than 100 matches the whole interval must be above that for the command to call it broken.
- **Spread:** the root of the mean squared distance of the win rates from even, in percentage points. The command says beside it what equal nations would give by chance in as many matches. All matches count for it, so it shows a change that the rate of one nation cannot.
- **Not proven:** a limit that lies inside the 95% interval. It counts neither as kept nor as broken. The command calls it "open" and lists it apart. Only for a path it says "broken" from 100 matches on as soon as the part itself is above 45%, which is stricter. Only more matches can settle it.
- **By the largest category:** the category in which the winner has most points. It is only there for comparison. It favours the category that gives more points to everybody.
- **Intervals** are those of Wilson for rates, with a confidence of 95%. With 24 nations, about one in 20 is outside its interval by chance.
- **Expansion without control:** a bot that takes land as fast as it can and never thinks of what it can [govern](../../docs/design/gameplay.md#governance-the-brake-on-fast-expansion). It is the planner with other limits, `planner.Uncontrolled`: a quarter of the people may be soldiers, it declares war for land without a cause, also on minor nations, at odds of 120 and not 200 to 250, two wars at a time and without money in reserve, never offers peace unless it is losing, demands all land that it can get, courts all minor nations that it can pay, builds farms without end, and builds no governor's seats. No level plays like that.
- **Measured growth:** the same planner at the same level, without a leaning, as the other bot.
- **The expansion test:** 12 nations that have neighbours, hard, every other one without control. Each seed is played twice, the second time the other way round, so each nation plays both ways on the same seat among the same nations. The average score of a nation must be lower without control. To make sure that the test tests something, those nations must also have got more land, and measured growth must keep its overextension below 25% at the end of each day, as the [design](../../docs/design/gameplay.md#governance-the-brake-on-fast-expansion) defines it.

## Latest results

**The nations are not balanced yet, but the paths are.** So `make balance` still fails, and task P8-08 is open.

Measured on 30 December 2026 with ruleset version 6: 112 matches, seeds 130001 to 130112, half of them on hard and half on insane, and 24 matches for expansion, seeds 131001 to 131012. The rules had been fixed on other seeds before, and the numbers of matches too.

| Limit | Result |
| --- | --- |
| Expansion without control scores below measured growth | Holds: -298 points, and the whole interval of -362 to -235 is below zero |
| No path has more than 45% of the victories | **Kept by all three, and proven for two.** Economy has 32.1% (24.2 to 41.3) and diplomacy 31.2% (23.4 to 40.3). Military has 36.6%, and its interval of 28.3 to 45.8% goes 0.8 points beyond the limit |
| Every nation wins 6.25% ± 3 points | **Broken** for the Delhi Sultanate, Austria and Vijayanagara. Not proven for the other 21, of which 16 won nothing |

"Before" is the measurement of the same day on commit c034730, with ruleset version 5: 56 matches, seeds 110001 to 110056, and 24 for expansion, seeds 111001 to 111012. There the military path had 82% (70 to 90), and Castile and Aragon, Poland-Lithuania and France were proven to win too often.

### Nations

The brackets have the 95% intervals. The place and the points are averages.

| Nation | Wins | Matches | Win rate | Limit | On hard | On insane | Before | Place | Economy | Diplomacy | Military | Total |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| delhi_sultanate | 37 | 69 | 53.6% (42.0 to 64.9) | broken | 52.9% | 54.3% | 0.0% | 2.2 | 746 | 819 | 559 | 2124 |
| austria | 25 | 63 | 39.7% (28.5 to 52.0) | broken | 50.0% | 31.4% | 0.0% | 3.2 | 725 | 817 | 418 | 1960 |
| vijayanagara | 23 | 77 | 29.9% (20.8 to 40.9) | broken | 28.9% | 30.8% | 0.0% | 3.0 | 753 | 739 | 498 | 1990 |
| aztec_triple_alliance | 12 | 83 | 14.5% (8.5 to 23.6) | open | 11.4% | 17.9% | 0.0% | 2.5 | 728 | 879 | 363 | 1970 |
| venice | 6 | 84 | 7.1% (3.3 to 14.7) | kept | 9.8% | 4.7% | 5.0% | 6.7 | 607 | 650 | 380 | 1637 |
| poland_lithuania | 4 | 73 | 5.5% (2.1 to 13.3) | kept | 5.0% | 6.1% | 40.0% | 3.9 | 688 | 712 | 444 | 1844 |
| ethiopia | 4 | 74 | 5.4% (2.1 to 13.1) | kept | 5.7% | 5.1% | 0.0% | 2.9 | 728 | 674 | 480 | 1882 |
| castile_and_aragon | 1 | 71 | 1.4% (0.2 to 7.6) | open | 0.0% | 2.6% | 50.0% | 8.8 | 480 | 674 | 334 | 1488 |
| safavid_persia | 0 | 71 | 0.0% (0.0 to 5.1) | open | 0.0% | 0.0% | 0.0% | 5.3 | 634 | 681 | 433 | 1748 |
| england | 0 | 78 | 0.0% (0.0 to 4.7) | open | 0.0% | 0.0% | 0.0% | 7.2 | 593 | 643 | 335 | 1572 |
| france | 0 | 75 | 0.0% (0.0 to 4.9) | open | 0.0% | 0.0% | 24.2% | 7.6 | 518 | 644 | 382 | 1544 |
| morocco | 0 | 77 | 0.0% (0.0 to 4.8) | open | 0.0% | 0.0% | 0.0% | 7.6 | 634 | 602 | 324 | 1560 |
| ayutthaya | 0 | 75 | 0.0% (0.0 to 4.9) | open | 0.0% | 0.0% | 0.0% | 7.9 | 508 | 734 | 293 | 1536 |
| ottoman_empire | 0 | 72 | 0.0% (0.0 to 5.1) | open | 0.0% | 0.0% | 11.9% | 9.0 | 499 | 630 | 334 | 1464 |
| inca_empire | 0 | 82 | 0.0% (0.0 to 4.5) | open | 0.0% | 0.0% | 0.0% | 9.7 | 525 | 637 | 255 | 1417 |
| kongo | 0 | 79 | 0.0% (0.0 to 4.6) | open | 0.0% | 0.0% | 0.0% | 9.9 | 568 | 549 | 290 | 1407 |
| songhai | 0 | 75 | 0.0% (0.0 to 4.9) | open | 0.0% | 0.0% | 0.0% | 10.5 | 519 | 599 | 262 | 1380 |
| joseon_korea | 0 | 77 | 0.0% (0.0 to 4.8) | open | 0.0% | 0.0% | 0.0% | 12.2 | 470 | 554 | 275 | 1298 |
| japan | 0 | 81 | 0.0% (0.0 to 4.5) | open | 0.0% | 0.0% | 0.0% | 12.4 | 511 | 573 | 206 | 1290 |
| mamluk_sultanate | 0 | 71 | 0.0% (0.0 to 5.1) | open | 0.0% | 0.0% | 0.0% | 13.3 | 444 | 547 | 259 | 1250 |
| ming_china | 0 | 72 | 0.0% (0.0 to 5.1) | open | 0.0% | 0.0% | 12.8% | 13.6 | 495 | 465 | 245 | 1205 |
| portugal | 0 | 69 | 0.0% (0.0 to 5.3) | open | 0.0% | 0.0% | 2.9% | 14.9 | 372 | 528 | 231 | 1130 |
| denmark | 0 | 76 | 0.0% (0.0 to 4.8) | open | 0.0% | 0.0% | 0.0% | 15.0 | 318 | 594 | 193 | 1105 |
| muscovy | 0 | 68 | 0.0% (0.0 to 5.3) | open | 0.0% | 0.0% | 0.0% | 15.2 | 400 | 548 | 145 | 1093 |

The win rates are 13.9 points from even, where equal nations would be 2.8 by chance. Before it was 13.1, and 4.0 by chance. **So the nations are as uneven as before, only others win.**

### Paths

| Path | Wins | Part of the victories | Limit | On hard | On insane | Before | By the largest category | Points of the winners | Points of all |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| economy | 36 | 32.1% (24.2 to 41.3) | kept | 23.2% (14.1 to 35.8) | 41.1% (29.2 to 54.1) | 14.3% (7.4 to 25.7) | 46.4% (37.5 to 55.6) | 809 | 562 |
| diplomacy | 35 | 31.2% (23.4 to 40.3) | kept | 30.4% (19.9 to 43.3) | 32.1% (21.4 to 45.2) | 3.6% (1.0 to 12.1) | 52.7% (43.5 to 61.7) | 852 | 645 |
| military | 41 | 36.6% (28.3 to 45.8) | open | 46.4% (34.0 to 59.3) | 26.8% (17.0 to 39.6) | 82.1% (70.2 to 90.0) | 0.9% (0.2 to 4.9) | 573 | 330 |

Hard and insane differ: on hard alone the military path has 46%, on insane 27%. With 56 matches each, neither is proven to be beyond the limit.

### Expansion

12 seeds, each played both ways, on hard. Measured growth had the better average place in 87.5% (74.7 to 100.0) of the matches.

| Growth | Place | First | Lost | Economy | Diplomacy | Military | Total | Provinces gained | Provinces lost | Most provinces |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| measured | 5.1 | 24 | 1 | 519 | 622 | 368 | 1508 | 2.8 | 1.1 | 10.9 |
| uncontrolled | 7.9 | 0 | 1 | 360 | 502 | 348 | 1210 | 2.9 | 5.3 | 10.2 |

Without control, overextension reaches 21% on day 4 and unrest 50, and of 8.6 provinces 5.6 are left at the end. Measured growth never has more than 1% overextension. Both sides gained nearly the same number of provinces, 2.8 and 2.9, because measured growth now courts more minor nations. If that turns around, the command says that the matches prove nothing, and the test needs other seats. Before, the difference was -219 points (-283 to -155).

### What was wrong

Three faults, found in the matches before the change:

- **The score measured size.** Net worth, income, strength and borders grow with the land, and nations start with 4 to 19 provinces. The winners had 92% of the largest army on average, all nations 43%. That made a victory one by the military path: 15 of these 46 winners had not a single war point.
- **A skirmish counted as a conquest.** The nation with the most war points got all 300 points for war. In the match with seed 110016 the Ottoman Empire got them for 8 war points, because nobody else had more.
- **Bots did not see their neighbours.** A bot measured the way to a minor nation between towns, and took it for infinitely far if it had seen only the land. Ayutthaya, Morocco, Songhai, Ming China and the Inca Empire had thousands of ducats and never courted anybody.

| What changed | Military path in the 112 matches of the final measurement |
| --- | --- |
| Only the bots, 82% in the 56 matches before | 58% |
| Also the [score](../../docs/design/gameplay.md#score): size for each province of the start, 300 points for a full war, 10% from strength to war, 5% from treaties to the Congress | 37% |

The first row was worked out from the measures of these matches, with the old rules.

### Why the nations are still uneven

- **Who has minor nations next door wins.** The points of a nation follow how much land it gained in proportion to its start (correlation 0.82). The Delhi Sultanate, Vijayanagara, the Aztecs and Austria get 3 or 4 minor nations in a match. Japan, Korea, Kongo, Denmark, Muscovy, Portugal and the Mamluks get none.
- **Bots hardly differ from match to match.** The points of one nation have a standard deviation of 84 to 378, mostly below 200, while the averages of the nations lie up to 1,000 apart. So a small lasting advantage becomes a win rate of nearly 0% or far above even.
- **Large nations now have the harder start.** They have as much around them as small ones, which is little in proportion. Ming China fell from an average place of 2.5 to 13.6.

### Options

Worked out from the measures of the final matches. None was adopted, and each would need new matches to be judged.

| Option | Spread | Economy, diplomacy, military |
| --- | --- | --- |
| The rules as they are | 13.8 | 32, 31, 37% |
| The old score | 11.3 | 34, 8, 58% |
| Size for each province of the start and 4 more | 12.2 | 26, 36, 38% |
| The same with 8 more | 11.7 | 25, 33, 42% |
| Size divided by the root of the provinces of the start | 11.4 | 22, 36, 42% |
| Points for each nation that make its average the same, fitted on one half of the matches and judged on the other | 10.2, by chance 4.0 | Not worked out |

No rule for the score gets near 3 points. What is left is the map: a price for a minor nation that grows with its land (today Hungary with 4 provinces costs as much as one with a single province), or something else to win for nations without any near them.
