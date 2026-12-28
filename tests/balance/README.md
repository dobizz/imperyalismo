# Balance suite

`make balance` lets bots play whole matches and says how often each nation and each path wins, and whether expansion without control pays. It prints tables, writes everything as JSON to `server/bin/balance.json` and `server/bin/expansion.json`, and ends with an error if a limit is broken. It needs no database. The code is in `server/internal/simulate` and `server/cmd/simulate`, because only code below `server/` can import the simulation.

| Command | What it does |
| --- | --- |
| `make balance BALANCE_SEED=90501` | 56 matches for nations and paths, and 24 for expansion. About an hour with 8 cores, on a machine that does nothing else |
| `make balance-short` | 12 and 4 matches, about 15 minutes. They find only large faults, and the expansion test can fail by chance |
| `make balance BALANCE_LEVELS=medium` | All nations play at this level |
| `make simulate ARGS="-balance -levels medium,hard -matches 20"` | Mixed levels: the seats of a match have them in turn |
| `make simulate ARGS="-balance -levels hard,insane -one-level -matches 20"` | All nations of a match have the same level, from match to match in turn |
| `make simulate ARGS="-expansion -levels hard -matches 4"` | The expansion test with drawn nations |

`BALANCE_SEED`, `EXPANSION_SEED`, `BALANCE_MATCHES`, `EXPANSION_MATCHES` and `BALANCE_LEVELS` change what `make balance` does, and `BALANCE_PARALLEL` how many matches run at a time. The same flags and code always give the same results.

**A stopped run goes on.** Each match is in `server/bin/balance.jsonl` or `expansion.jsonl` as soon as it is over. The same command plays only the missing ones, and its results are those of a run without a stop. It refuses a file from other options, content or code: delete it, or name another one with `make balance BALANCE_NAME=-second`. `make simulate` has the flag `-results` for this. Choose the number of matches before you look at the results.

## The matches

- 7 days, to the end, with 16 nations drawn by the seed from the 24.
- **All nations have the same level**, hard and insane in turn. With one level nobody wins because it plays better than the others. Easy and medium are left out because without a cause they start no war, so one of the three paths would hardly be open. Both levels are reported on their own too. The limits hold for all matches together.
- Bots play with the [leanings](../../docs/design/architecture.md#leanings) of their nations, as in the game.

## Definitions

They were written down before the measurement. Do not change them, nor the limits, to make a result look better.

- **Win rate of a nation:** its victories in percent of the matches in which it played. Even is 1 of 16, which is 6.25%. The limit is even ± 3 points, from [world-and-history.md](../../docs/design/world-and-history.md#choosing-a-nation). It is *broken* if the whole 95% interval is outside, *open* if only the rate is, and else *kept*.
- **Path of a winner:** the category of the [score](../../docs/design/gameplay.md#score), economy, diplomacy or military, in which it has the most points more than the average nation of its match. That is what brought it to the first place: points that everybody has decide nothing. No path may have more than 45% of the victories. With fewer than 100 matches the whole interval must be above that for the command to call it broken.
- **Not proven:** a limit that lies inside the 95% interval. It counts neither as kept nor as broken, whatever the command says about broken limits. Only more matches can settle it.
- **By the largest category:** the category in which the winner has most points. It is only there for comparison. It favours the category that gives more points to everybody.
- **Intervals** are those of Wilson for rates, with a confidence of 95%. With 24 nations, about one in 20 is outside its interval by chance.
- **Expansion without control:** a bot that takes land as fast as it can and never thinks of what it can [govern](../../docs/design/gameplay.md#governance-the-brake-on-fast-expansion). It is the planner with other limits, `planner.Uncontrolled`: a quarter of the people may be soldiers, it declares war for land without a cause, also on minor nations, at odds of 120 and not 200 to 250, two wars at a time and without money in reserve, never offers peace unless it is losing, demands all land that it can get, courts all minor nations that it can pay, builds farms without end, and builds no governor's seats. No level plays like that.
- **Measured growth:** the same planner at the same level, without a leaning, as the other bot.
- **The expansion test:** 12 nations that have neighbours, hard, every other one without control. Each seed is played twice, the second time the other way round, so each nation plays both ways on the same seat among the same nations. The average score of a nation must be lower without control. To make sure that the test tests something, those nations must also have got more land.

## Latest results

**The nations are not balanced yet.** That is accepted for now. They must be measured again now that the many minor nations of task P9-02 exist, because they change who has whom as a neighbour. Until then the limits stay, `make balance` fails, and task P8-08 is open.

Measured on 28 December 2026 with the present score: 56 matches, seeds 93001 to 93056, half of them on hard and half on insane, and 24 matches for expansion, seeds 94001 to 94012. The numbers of matches were set beforehand by what fits into an hour. They are few, so the intervals are wide: a nation without a victory in 40 matches may still win up to 9%.

| Limit | Result |
| --- | --- |
| Expansion without control scores below measured growth | Holds: -178 points, and the whole interval of -252 to -103 is below zero |
| No path has more than 45% of the victories | **Not proven**: military has 48.2%, with an interval of 35.7 to 61.0%. Economy has 37.5%, with 26.0 to 50.6% |
| Every nation wins 6.25% ± 3 points | **Broken** for Poland-Lithuania and Ming China. Not proven for the other 22 |

"Before" is the measurement of 27 December 2026: 200 matches, seeds 90501 to 90700, when minor nations that joined in peace gave no points for vassals.

### Nations

The brackets have the 95% intervals. The place and the points are averages.

| Nation | Wins | Matches | Win rate | Limit | On hard | On insane | Before | Place | Economy | Diplomacy | Military | Total |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| poland_lithuania | 21 | 38 | 55.3% (39.7 to 69.8) | broken | 76.2% | 29.4% | 10.9% | 2.5 | 657 | 768 | 513 | 1937 |
| ming_china | 12 | 34 | 35.3% (21.5 to 52.1) | broken | 0.0% | 75.0% | 49.2% | 2.1 | 863 | 369 | 696 | 1928 |
| france | 6 | 37 | 16.2% (7.7 to 31.1) | open | 5.9% | 25.0% | 15.8% | 3.6 | 587 | 610 | 596 | 1793 |
| inca_empire | 5 | 39 | 12.8% (5.6 to 26.7) | open | 25.0% | 4.3% | 26.6% | 2.8 | 731 | 634 | 534 | 1898 |
| castile_and_aragon | 5 | 39 | 12.8% (5.6 to 26.7) | open | 15.8% | 10.0% | 34.5% | 4.4 | 611 | 654 | 494 | 1759 |
| ottoman_empire | 5 | 43 | 11.6% (5.1 to 24.5) | open | 15.0% | 8.7% | 5.5% | 3.6 | 691 | 613 | 550 | 1853 |
| austria | 2 | 32 | 6.2% (1.7 to 20.1) | kept | 5.9% | 6.7% | 0.0% | 6.9 | 474 | 821 | 278 | 1574 |
| england | 0 | 39 | 0.0% (0.0 to 9.0) | open | 0.0% | 0.0% | 0.0% | 4.7 | 465 | 914 | 283 | 1662 |
| mamluk_sultanate | 0 | 37 | 0.0% (0.0 to 9.4) | open | 0.0% | 0.0% | 0.0% | 6.6 | 481 | 608 | 348 | 1436 |
| japan | 0 | 33 | 0.0% (0.0 to 10.4) | open | 0.0% | 0.0% | 0.0% | 7.0 | 535 | 647 | 247 | 1429 |
| portugal | 0 | 38 | 0.0% (0.0 to 9.2) | open | 0.0% | 0.0% | 3.6% | 7.2 | 456 | 577 | 413 | 1446 |
| delhi_sultanate | 0 | 30 | 0.0% (0.0 to 11.3) | open | 0.0% | 0.0% | 0.0% | 8.2 | 409 | 668 | 270 | 1347 |
| denmark | 0 | 32 | 0.0% (0.0 to 10.7) | open | 0.0% | 0.0% | 0.0% | 8.4 | 387 | 661 | 304 | 1351 |
| joseon_korea | 0 | 41 | 0.0% (0.0 to 8.6) | open | 0.0% | 0.0% | 0.0% | 8.9 | 422 | 624 | 285 | 1331 |
| vijayanagara | 0 | 35 | 0.0% (0.0 to 9.9) | open | 0.0% | 0.0% | 0.0% | 10.9 | 449 | 590 | 244 | 1282 |
| ayutthaya | 0 | 43 | 0.0% (0.0 to 8.2) | open | 0.0% | 0.0% | 0.0% | 10.9 | 353 | 686 | 216 | 1255 |
| safavid_persia | 0 | 36 | 0.0% (0.0 to 9.6) | open | 0.0% | 0.0% | 0.0% | 11.8 | 406 | 590 | 258 | 1253 |
| venice | 0 | 41 | 0.0% (0.0 to 8.6) | open | 0.0% | 0.0% | 0.0% | 12.2 | 335 | 635 | 187 | 1157 |
| aztec_triple_alliance | 0 | 37 | 0.0% (0.0 to 9.4) | open | 0.0% | 0.0% | 0.0% | 12.3 | 347 | 696 | 180 | 1223 |
| kongo | 0 | 44 | 0.0% (0.0 to 8.0) | open | 0.0% | 0.0% | 0.0% | 12.4 | 375 | 629 | 201 | 1205 |
| muscovy | 0 | 38 | 0.0% (0.0 to 9.2) | open | 0.0% | 0.0% | 0.0% | 12.6 | 441 | 589 | 168 | 1197 |
| ethiopia | 0 | 33 | 0.0% (0.0 to 10.4) | open | 0.0% | 0.0% | 0.0% | 13.2 | 358 | 657 | 191 | 1206 |
| morocco | 0 | 37 | 0.0% (0.0 to 9.4) | open | 0.0% | 0.0% | 0.0% | 14.2 | 366 | 605 | 187 | 1159 |
| songhai | 0 | 40 | 0.0% (0.0 to 8.8) | open | 0.0% | 0.0% | 0.0% | 15.8 | 294 | 594 | 196 | 1085 |

Austria is the only nation whose rate is within the limit, but its interval is much wider than that. 17 nations have not won at all. 16 of them had no victory in the 200 matches before either, which was enough to call them broken.

### Paths

| Path | Wins | Part of the victories | On hard | On insane | Before | By the largest category | Points of the winners | Points of all |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| economy | 21 | 37.5% (26.0 to 50.6) | 25.0% (12.7 to 43.4) | 50.0% (32.6 to 67.4) | 43.0% (36.3 to 49.9) | 37.5% (26.0 to 50.6) | 756 | 478 |
| diplomacy | 8 | 14.3% (7.4 to 25.7) | 28.6% (15.2 to 47.1) | 0.0% (0.0 to 12.1) | 2.5% (1.1 to 5.7) | 48.2% (35.7 to 61.0) | 690 | 643 |
| military | 27 | 48.2% (35.7 to 61.0) | 46.4% (29.5 to 64.2) | 50.0% (32.6 to 67.4) | 54.5% (47.6 to 61.2) | 14.3% (7.4 to 25.7) | 642 | 327 |

### Expansion

12 seeds, each played both ways, on hard. Measured growth had the better average place in 64.6% (43.3 to 85.9) of the matches.

| Growth | Place | First | Economy | Diplomacy | Military | Total | Provinces gained | Provinces lost | Most provinces |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| measured | 5.7 | 21 | 548 | 618 | 409 | 1574 | 1.1 | 1.0 | 9.1 |
| uncontrolled | 7.3 | 3 | 405 | 531 | 461 | 1397 | 1.6 | 4.1 | 9.3 |

Without control, overextension is 18 to 22% on days 4 and 5, unrest is about 50 on days 5 and 6, and of 8.4 provinces 5.6 are left at the end. Before, with seeds 90501 to 90512, the difference was -47 points (-117 to 24), which was not proven.

### Why the limits are broken

This is from the 200 matches before the change of the score, except where it says otherwise.

- **The start decides.** The number of provinces at the start explains most of the win rate (correlation 0.88). It goes from 4, for Austria, Ethiopia, Kongo and Morocco, to 19 for Ming China, and every nation starts with people in proportion. 80% of the winners never gained a province, and the average nation gains 0.4 in a match.
- **The other winners had a small neighbour to take or court.** France won 19 of 34 matches in which it gained land and 1 of 93 others. Poland-Lithuania won 15 of 124 and 0 of 14: Hungary, a minor nation with 4 provinces, joins it.
- **Bots hardly differ from match to match,** so a small lasting advantage becomes a win rate of nearly 0% or far above even.
- **The military path pays for size.** Winners lead the average nation by 230 points in army strength, 144 in net worth, 121 in income and 83 in borders. Diplomacy cannot win: nearly all nations have almost full points for reputation and treaties, and almost none for vassals. The change of the score is meant for that: diplomacy now has 14.3% of the victories, all on hard. As the table below foresaw, the price is that Poland-Lithuania, which Hungary joins, wins about half of its matches.

### Options

The second one was adopted on 27 December 2026. The table is from before that. The first three only change the score. The bots do not look at it, so the recorded matches show exactly what they would have scored, but not how people would react.

| Option | Effect |
| --- | --- |
| A factor on the score of each nation, fitted to its win rate | Judged on matches that were not used to fit it: the spread of the win rates falls from 12.7 to 4.2 points, where chance alone gives 3.0. Diplomacy then has 62% of the victories |
| **Adopted:** minor nations that joined in peace count as vassals | Economy 44%, diplomacy 14%, military 42%. Poland-Lithuania wins 51% |
| Points for size are divided by the size at the start, to the power of 0.3 | Ming China falls to 16%, Poland-Lithuania rises to 52%, military to 66% |
| 8 provinces for every nation, 24 matches | Austria wins all its matches. 71% if Hungary and Scotland also have only one province |

The spread is the root of the mean squared distance from 6.25%.
