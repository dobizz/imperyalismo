# Balance suite

`make balance` lets bots play whole matches and says how often each nation and each path wins, and whether expansion without control pays. It prints tables, writes everything as JSON to `server/bin/balance.json` and `server/bin/expansion.json`, and ends with an error if a limit is broken. It needs no database. The code is in `server/internal/simulate` and `server/cmd/simulate`, because only code below `server/` can import the simulation.

| Command | What it does |
| --- | --- |
| `make balance BALANCE_SEED=90501` | 200 matches for nations and paths, and 24 for expansion. 5 to 8 hours with 8 cores |
| `make balance-short` | 12 and 4 matches, about 30 minutes. They find only large faults, and the expansion test can fail by chance |
| `make balance BALANCE_LEVELS=medium` | All nations play at this level |
| `make simulate ARGS="-balance -levels medium,hard -matches 20"` | Mixed levels: the seats of a match have them in turn |
| `make simulate ARGS="-balance -levels hard,insane -one-level -matches 20"` | All nations of a match have the same level, from match to match in turn |
| `make simulate ARGS="-expansion -levels hard -matches 4"` | The expansion test with drawn nations |

`BALANCE_SEED`, `BALANCE_MATCHES`, `EXPANSION_MATCHES` and `BALANCE_LEVELS` change what `make balance` does. The same flags and code always give the same results.

## The matches

- 7 days, to the end, with 16 nations drawn by the seed from the 24.
- **All nations have the same level**, hard and insane in turn. With one level nobody wins because it plays better than the others. Easy and medium are left out because without a cause they start no war, so one of the three paths would hardly be open. Both levels are reported on their own too. The limits hold for all matches together.
- Bots play with the [leanings](../../docs/design/architecture.md#leanings) of their nations, as in the game.

## Definitions

They were written down before the measurement. Do not change them, nor the limits, to make a result look better.

- **Win rate of a nation:** its victories in percent of the matches in which it played. Even is 1 of 16, which is 6.25%. The limit is even ± 3 points, from [world-and-history.md](../../docs/design/world-and-history.md#choosing-a-nation). It is *broken* if the whole 95% interval is outside, *open* if only the rate is, and else *kept*.
- **Path of a winner:** the category of the [score](../../docs/design/gameplay.md#score), economy, diplomacy or military, in which it has the most points more than the average nation of its match. That is what brought it to the first place: points that everybody has decide nothing. No path may have more than 45% of the victories. With fewer than 100 matches the whole interval must be above that.
- **By the largest category:** the category in which the winner has most points. It is only there for comparison. It favours the category that gives more points to everybody.
- **Intervals** are those of Wilson for rates, with a confidence of 95%. With 24 nations, about one in 20 is outside its interval by chance.
- **Expansion without control:** a bot that takes land as fast as it can and never thinks of what it can [govern](../../docs/design/gameplay.md#governance-the-brake-on-fast-expansion). It is the planner with other limits, `planner.Uncontrolled`: a quarter of the people may be soldiers, it declares war for land without a cause, also on minor nations, at odds of 120 and not 200 to 250, two wars at a time and without money in reserve, never offers peace unless it is losing, demands all land that it can get, courts all minor nations that it can pay, builds farms without end, and builds no governor's seats. No level plays like that.
- **Measured growth:** the same planner at the same level, without a leaning, as the other bot.
- **The expansion test:** 12 nations that have neighbours, hard, every other one without control. Each seed is played twice, the second time the other way round, so each nation plays both ways on the same seat among the same nations. The average score of a nation must be lower without control. To make sure that the test tests something, those nations must also have got more land.

## Latest results

Measured on 27 December 2026: 200 matches, seeds 90501 to 90700, half of them on hard and half on insane, and 24 matches for expansion, seeds 90501 to 90512. Seeds 90301 to 90499 were used to try things out and are not in the tables.

| Limit | Result |
| --- | --- |
| Expansion without control scores below measured growth | Holds, but not proven: -47 points, and the interval of -117 to 24 includes zero |
| No path has more than 45% of the victories | **Broken**: military has 54.5% |
| Every nation wins 6.25% ± 3 points | **Broken** for 21 of 24 nations |

### Nations

The brackets have the 95% intervals. The place and the points are averages.

| Nation | Wins | Matches | Win rate | Limit | On hard | On insane | Place | Economy | Diplomacy | Military | Total |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| ming_china | 66 | 134 | 49.2% (40.9 to 57.6) | broken | 21.2% | 76.5% | 1.8 | 869 | 355 | 694 | 1918 |
| castile_and_aragon | 49 | 142 | 34.5% (27.2 to 42.6) | broken | 59.7% | 12.0% | 3.0 | 644 | 671 | 501 | 1816 |
| inca_empire | 38 | 143 | 26.6% (20.0 to 34.4) | broken | 40.9% | 12.5% | 2.3 | 714 | 631 | 513 | 1858 |
| france | 20 | 127 | 15.8% (10.4 to 23.1) | broken | 1.5% | 31.1% | 3.9 | 561 | 616 | 543 | 1720 |
| poland_lithuania | 15 | 138 | 10.9% (6.7 to 17.2) | open | 8.3% | 13.6% | 3.3 | 665 | 566 | 565 | 1796 |
| ottoman_empire | 7 | 128 | 5.5% (2.7 to 10.9) | kept | 8.6% | 2.9% | 3.2 | 676 | 576 | 536 | 1788 |
| portugal | 5 | 138 | 3.6% (1.6 to 8.2) | kept | 7.7% | 0.0% | 6.7 | 453 | 589 | 396 | 1439 |
| mamluk_sultanate | 0 | 126 | 0.0% (0.0 to 3.0) | broken | 0.0% | 0.0% | 6.3 | 488 | 607 | 350 | 1444 |
| england | 0 | 137 | 0.0% (0.0 to 2.7) | broken | 0.0% | 0.0% | 6.7 | 463 | 662 | 282 | 1407 |
| japan | 0 | 138 | 0.0% (0.0 to 2.7) | broken | 0.0% | 0.0% | 6.9 | 519 | 656 | 246 | 1421 |
| denmark | 0 | 135 | 0.0% (0.0 to 2.8) | broken | 0.0% | 0.0% | 8.3 | 378 | 677 | 294 | 1349 |
| delhi_sultanate | 0 | 134 | 0.0% (0.0 to 2.8) | broken | 0.0% | 0.0% | 8.5 | 396 | 682 | 259 | 1337 |
| joseon_korea | 0 | 136 | 0.0% (0.0 to 2.8) | broken | 0.0% | 0.0% | 8.7 | 419 | 635 | 281 | 1334 |
| austria | 0 | 124 | 0.0% (0.0 to 3.0) | broken | 0.0% | 0.0% | 8.8 | 425 | 675 | 241 | 1341 |
| ayutthaya | 0 | 136 | 0.0% (0.0 to 2.8) | broken | 0.0% | 0.0% | 11.0 | 348 | 693 | 212 | 1253 |
| vijayanagara | 0 | 123 | 0.0% (0.0 to 3.0) | broken | 0.0% | 0.0% | 11.2 | 445 | 591 | 230 | 1266 |
| safavid_persia | 0 | 139 | 0.0% (0.0 to 2.7) | broken | 0.0% | 0.0% | 11.9 | 405 | 591 | 256 | 1252 |
| aztec_triple_alliance | 0 | 125 | 0.0% (0.0 to 3.0) | broken | 0.0% | 0.0% | 12.1 | 344 | 706 | 174 | 1225 |
| venice | 0 | 129 | 0.0% (0.0 to 2.9) | broken | 0.0% | 0.0% | 12.1 | 362 | 628 | 213 | 1202 |
| muscovy | 0 | 137 | 0.0% (0.0 to 2.7) | broken | 0.0% | 0.0% | 12.1 | 443 | 596 | 181 | 1220 |
| kongo | 0 | 129 | 0.0% (0.0 to 2.9) | broken | 0.0% | 0.0% | 13.1 | 371 | 612 | 198 | 1181 |
| ethiopia | 0 | 135 | 0.0% (0.0 to 2.8) | broken | 0.0% | 0.0% | 13.3 | 360 | 649 | 187 | 1196 |
| morocco | 0 | 128 | 0.0% (0.0 to 2.9) | broken | 0.0% | 0.0% | 14.2 | 365 | 603 | 179 | 1148 |
| songhai | 0 | 139 | 0.0% (0.0 to 2.7) | broken | 0.0% | 0.0% | 15.8 | 289 | 595 | 189 | 1073 |

### Paths

| Path | Wins | Part of the victories | On hard | On insane | By the largest category | Points of the winners | Points of all |
| --- | --- | --- | --- | --- | --- | --- | --- |
| economy | 86 | 43.0% (36.3 to 49.9) | 25.0% (17.6 to 34.3) | 61.0% (51.2 to 70.0) | 60.0% (53.1 to 66.5) | 779 | 476 |
| diplomacy | 5 | 2.5% (1.1 to 5.7) | 3.0% (1.0 to 8.4) | 2.0% (0.6 to 7.0) | 22.0% (16.8 to 28.2) | 568 | 619 |
| military | 109 | 54.5% (47.6 to 61.2) | 72.0% (62.5 to 79.9) | 37.0% (28.2 to 46.8) | 18.0% (13.3 to 23.9) | 680 | 323 |

### Expansion

12 seeds, each played both ways, on hard. Measured growth had the better average place in 58.3% (38.0 to 78.6) of the matches.

| Growth | Place | First | Economy | Diplomacy | Military | Total | Provinces gained | Provinces lost | Most provinces |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| measured | 6.2 | 18 | 531 | 588 | 363 | 1481 | 0.8 | 0.8 | 8.8 |
| uncontrolled | 6.8 | 6 | 411 | 529 | 495 | 1435 | 1.4 | 3.9 | 9.1 |

Without control, overextension is 19 to 23% on days 4 and 5, unrest is about 50 from day 5 on, and of 8.6 provinces 5.6 are left at the end.

### Why the limits are broken

- **The start decides.** The number of provinces at the start explains most of the win rate (correlation 0.88). It goes from 4, for Austria, Ethiopia, Kongo and Morocco, to 19 for Ming China, and every nation starts with people in proportion. 80% of the winners never gained a province, and the average nation gains 0.4 in a match.
- **The other winners had a small neighbour to take or court.** France won 19 of 34 matches in which it gained land and 1 of 93 others. Poland-Lithuania won 15 of 124 and 0 of 14: Hungary, a minor nation with 4 provinces, joins it.
- **Bots hardly differ from match to match,** so a small lasting advantage becomes a win rate of nearly 0% or far above even.
- **The military path pays for size.** Winners lead the average nation by 230 points in army strength, 144 in net worth, 121 in income and 83 in borders. Diplomacy cannot win: nearly all nations have almost full points for reputation and treaties, and almost none for vassals.

### Options

No option was adopted. The first three only change the score. The bots do not look at it, so the recorded matches show exactly what they would have scored, but not how people would react.

| Option | Effect |
| --- | --- |
| A factor on the score of each nation, fitted to its win rate | Judged on matches that were not used to fit it: the spread of the win rates falls from 12.7 to 4.2 points, where chance alone gives 3.0. Diplomacy then has 62% of the victories |
| Minor nations that joined in peace count as vassals | Economy 44%, diplomacy 14%, military 42%. Poland-Lithuania wins 51% |
| Points for size are divided by the size at the start, to the power of 0.3 | Ming China falls to 16%, Poland-Lithuania rises to 52%, military to 66% |
| 8 provinces for every nation, 24 matches | Austria wins all its matches. 71% if Hungary and Scotland also have only one province |

The spread is the root of the mean squared distance from 6.25%.
