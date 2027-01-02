# World and history

## Accuracy rules

1. Every nation, ruler, place, technology and event in `content/` has a `sources` list with at least one citable reference.
2. Uncertain dates are marked `circa: true`. Never invent a name to fill a gap.
3. Use the period name with a modern gloss: "Edo (Tokyo)".
4. Where a game rule differs from history, set `ahistorical: true` and explain it.
5. A match starts from history and then diverges. Events have conditions, not guarantees.

### Difficult history

This period includes slavery, forced labour, epidemics and the destruction of peoples. The game must not hide this or make it a reward.

- Enslaved people are never a tradable good or a unit. Events and the in-game encyclopedia describe the slave trade plainly, along with resistance to it. The encyclopedia has a page of its own for it, in `content/topics`.
- Peoples outside Europe are full playable nations with their own strengths. No map region is labelled empty when people lived there.
- Epidemics are events that harm, never a tool a player can use.
- A reader with relevant expertise reviews nation and event text before release (task P9-09).

## Map projection and sources

`server/cmd/mapgen` makes the map. Its [README](../../server/cmd/mapgen/README.md) lists the terrain rules, the licences and the approximations.

- **Projection:** equirectangular. A hex is 1° of longitude wide and rows are 0.9° of latitude apart. Shapes are true at the equator and look wider towards the poles.
- **Extent:** from 78°N to 57°S. This leaves out Antarctica and the far north of Greenland and Svalbard, and includes Cape Horn.
- **Seam:** 169°W, in the Bering Strait. No land on the map crosses it. Saint Lawrence Island, which would, is too small to appear.
- **Position:** the centre of row `r`, column `c` is at latitude 77.55 − 0.9`r` and longitude −168.5 + `c`, plus 0.5 in odd rows.
- **Sources:** Natural Earth (coasts, lakes, regions), ETOPO5 (relief), Beck et al. 2023 (climate) and HYDE 3.3 (cropland in 1500).
- **Small places:** a hex is up to 111 km wide. Important islands, straits and isthmuses that the grid would lose are kept by an explicit list with a reason and source for each.
- **Sea zones:** named seas follow Natural Earth and the International Hydrographic Organization. Oceans are cut into parts such as "Western North Pacific". The borders are a game rule: each hex joins the nearest zone.

## Playable nations in 1500

There are 24 for 16 seats, so random assignment varies. Task P9-01 verifies each with sources.

| Region | Nations |
| --- | --- |
| Europe | Portugal, Castile and Aragon, England, France, Venice, Austria, Poland-Lithuania, Muscovy, Denmark |
| Middle East and Africa | Ottoman Empire, Mamluk Sultanate, Safavid Persia (1501), Morocco, Songhai, Ethiopia, Kongo |
| Asia | Ming China, Joseon Korea, Japan, Ayutthaya, Vijayanagara, Delhi Sultanate |
| Americas | Aztec Triple Alliance, Inca Empire |

Notes for the content author:

- Safavid rule begins in 1501, and most of its land followed within ten years. So that it is playable, it starts with those early conquests, marked `ahistorical: true` with an explanation.
- Japan was politically divided in 1500. It is one seat, with unrest at the start.
- Isolated nations get enough local resources and an early exploration path to be viable.

[Minor nations](gameplay.md#minor-nations) are computer-run. There are 44, in `content/nations/minor.yaml`:

| Region | Minor nations |
| --- | --- |
| Europe | Scotland, Hungary, Florence, Genoa, Papal States, Naples, Swiss Confederacy, Teutonic Order, Moldavia, Wallachia |
| Africa and West Asia | Tunis, Tlemcen, Benin, Mali, Bornu, Adal, Kilwa, Mutapa, Yemen, Hormuz, Kartli, Timurid Khorasan |
| South Asia | Bengal, Gujarat, Bahmani Sultanate, Gajapati Empire, Mewar, Calicut, Kotte |
| Southeast and East Asia | Đại Việt, Hanthawaddy, Malacca, Aceh, Brunei, Maynila and Tondo, Sulu, Ternate, Ryukyu |
| Americas | Kʼicheʼ, Tutul-Xiu, Petén Itzá, Purépecha, Muisca, Mapuche |

- **Everybody else:** every province without an owner names the people who live there and a source. A test checks that. Many states of the time are only on the map like this, such as Bohemia, Kano, Ava or Majapahit.
- **Maynila and Tondo** lay on two banks of one river. A hex is too large to part them, so they are one nation.
- **Genoa** had a French governor in 1500, and the **Mapuche** had no state. Both are marked `ahistorical`.
- **Vassals:** Moldavia, Wallachia, the Teutonic Order, Aceh and perhaps Sulu owed tribute or service to a neighbour. They ruled themselves, so they are nations.
- **Bohemia** also stays without an owner because Venice would otherwise find no speciality within reach.

### Leanings of the bots

Each playable nation has one leaning, which a bot follows a little when it plays the nation. [Architecture](architecture.md#leanings) says how. A person who plays the nation is free of it.

A leaning describes what the government of a state did around 1500, never the character of a people. Every state of the time traded, fought and negotiated, so it only says what stood out in the sources. The `reason` in `content/nations` names the rulers and deeds, and what speaks against it. The sources stand beside it.

| Leaning | Nations |
| --- | --- |
| Trade | Portugal, Venice, Mamluk Sultanate, Japan, Ayutthaya, Vijayanagara |
| Expansion | Castile and Aragon, France, Muscovy, Safavid Persia, Aztec Triple Alliance, Inca Empire |
| Caution | England, Ottoman Empire, Ming China, Morocco |
| Diplomacy | Austria, Poland-Lithuania, Denmark, Ethiopia, Kongo |
| Learning | Songhai, Joseon Korea, Delhi Sultanate |

- Conquest is told as conquest. That a leaning is called expansion is no praise, and it earns nothing.
- **Morocco** has the thinnest evidence: a weak dynasty and one treaty. **Ayutthaya** also turned to its hinterland.
- **Learning** is about the patronage of rulers. Songhai took slaves in its conquests, the Delhi Sultanate destroyed temples and made war, and the king of Joseon in 1500 persecuted scholars. Their reasons say so.
- The leaning is a simplification for the game. The review of task P9-09 covers it too.

## Choosing a nation

- **Standard players** are assigned a random free nation when the match starts.
- **Premium players** may reserve one in the lobby, first come, first served. A unique key on `(match_id, nation_key)` settles simultaneous claims.
- Reservations are settled before random assignment, so a standard player never loses a nation already given.
- The goal is that choice is a matter of taste, not power: in bot tests each nation wins within 3 percentage points of even, which is 6.25% with 16 nations.
- **The nations are not balanced yet.** In 112 matches of 30 December 2026 the Delhi Sultanate won 54% of its matches, Austria 40% and Vijayanagara 30%, all clearly beyond the limit. The Aztecs, Venice, Poland-Lithuania, Ethiopia and Castile and Aragon won 1 to 15%, and the other 16 none. No rule for the score that was tried makes the nations even, see the [balance suite](../../tests/balance/README.md#why-the-nations-are-still-uneven).

## Encyclopedia

The game has a page with its own address for each good, nation, technology, historical event and topic of history, for every signed-in player, in a match and outside one. The names in the game open them.

| Page | Shows |
| --- | --- |
| Good | Kind, deposit, what makes and uses it, technologies that change its output, and the regions where it can lie with their sources |
| Nation | Rulers in 1500, culture, capital and provinces at the start, starting technology, [leaning](#leanings-of-the-bots) with its reason, and the events that can concern it |
| Technology | Branch, year, points, what it needs, leads to and does, and who knows it at the start |
| Topic | Only its text. Topics are parts of history that no rule of the game stands for. The first is [the trade in enslaved people and the resistance to it](#difficult-history) |
| Event | Years, how often, whom it concerns, its text, effects, and choices with the default |

- **History comes from `content/` alone.** The pages show its texts, explanations and sources word for word, also those about [difficult history](#difficult-history). The client adds rules of the game, but no statement about history. Where the content gives no source, the page says so.
- **Texts about history:** a good, nation or technology can have a short text, which says what it was and why it mattered. It is shown first. It needs sources, like every historical statement. Entries without one show only the rules and their sources.
- **Nothing about a match.** The pages are the same for everybody and at every time, and the server does not know from which match they are read. The page of an event never says whether or when it happened, not even to a nation that was asked. Only the [history panel](gameplay.md#historical-events) tells that, by its own rules.
- **Conditions of an event** are left out, and the page says that there are some. So are the weights and numbers of [deposits](#resource-placement). Both are in the public repository and no secret, but would read as a promise about the match.
- **Regions of deposits** are where a good can lie in any match. Regions with a weight of 0 are left out.

## Resource placement

Geography is fixed, and deposits are generated from a secret per-match seed:

1. Each good lists regions with a weight. A weight of 0 means it never appears there.
2. Each region has a minimum and maximum, so every match is playable.
3. Each start position is guaranteed food, timber and one tradable speciality within reach.
4. Minerals stay hidden until prospected: see [prospecting](gameplay.md#prospecting).

"Within reach" means a nation's own land, and land without an owner within 5 hexes of its capital. Food and timber must be on its own land, because nobody can build on land without an owner: where the nation's terrain gives no food or no timber, it gets a deposit of grain or timber there. Specialities are the regional and precious goods, cotton, copper and tin. The start guarantees are placed first, then the minimum of each region, then the rest by weight.

The provinces, weights and sources of each region are in `content/map/deposits`. A mineral region says that the mineral is in the ground, even if it was found after 1500.

| Good | Regions in 1500 |
| --- | --- |
| Spices | Maluku, Malabar, Sri Lanka, Sumatra |
| Cotton | India, lower Yangtze, West Africa, Mesoamerica, Andes and Pacific coast; Egypt (smaller) |
| Silk | China, Persia; Italy, Spain, Korea (smaller) |
| Tea | China, Japan |
| Coffee | Yemen, Ethiopia |
| Cacao, tobacco | Mesoamerica; tobacco also in wider America |
| Sugar | India, Mediterranean, Morocco, Atlantic islands |
| Silver | Andes, Mexico, Central Europe, Balkans, Japan; Lyonnais (smaller) |
| Gold | West Africa, Andes, Mexico, Hungary |
| Gems | Golconda, Sri Lanka, Burma, Badakhshan, northern Andes |
| Furs | Siberia, northern Russia, North America, Scandinavia |
| Porcelain clay | China, Korea |
| Tin | Malay Peninsula, Cornwall, Bohemia, Andes, Yunnan |
| Copper | Sweden, Hungary, Anatolia, Kongo, Yunnan, Japan, Andes, Michoacán, Lake Superior |
| Iron ore | Europe, China, India, Japan, West and Central Africa, Mexico, Lake Superior |
| Coal | England, Rhine, Silesia, China, Bengal, Mexico, northern Andes |
| Sulfur | Sicily, Japan, Persia, Java, Mexico, Yunnan |
| Saltpeter | Northern India, northern China |
| Horses | Eurasia and North Africa; none in the Americas until traded |

Some crops can be transplanted to a similar climate after a technology and an event, as happened historically.

## Starting technology

Every technology has an `available_from` year, taken from history. **No route unlocks it earlier**: not research, trade, spying or an event. A nation's starting knowledge has three layers:

1. **Common:** what every nation knew by 1500: crop farming, weaving, copper working, pottery, boat building, town walls, and tribute and taxation. The other numbers of the game already include it, so it has no effects.
2. **Regional:** what neighbours shared.
3. **Head start:** one technology that only this nation has at the start. Others can obtain it by research, treaty or espionage.

### Balance

Each technology has a value in `content/balance`. Regional knowledge plus head start must be worth the same for all 24 nations, within 5%. A nation with little regional knowledge therefore gets a stronger head start. The packages are now worth 99 or 100 points each. Bot matches then check the real effect on win rates (task P8-08).

### Head starts

The sources are in `content/techs/head_starts.yaml`. The year is the earliest that they support, and often uncertain. A star marks an entry that is `ahistorical`, mostly because other peoples knew the technology too.

| Nation | Head start | Known from | Helps |
| --- | --- | --- | --- |
| Portugal | Ocean-going caravel | about 1445 | Ships, sea transport |
| Castile and Aragon | Merino wool husbandry | about 1450 | Wool, income |
| England | Broadcloth finishing * | about 1495 | Fabric, clothing |
| France | Standing cavalry companies | 1445 | Cavalry upkeep and recruiting |
| Venice | Double-entry banking * | 1340 | Income, credit, tariffs |
| Austria | Imperial postal relay * | 1490 | Administration, income |
| Poland-Lithuania | River grain trade | 1466 | Grain, transport |
| Muscovy | Service-estate cavalry * | 1478 | Cavalry cost and upkeep |
| Denmark | Sound toll | 1429 | Tariffs, income |
| Ottoman Empire | Janissary corps * | about 1380 | Infantry |
| Mamluk Sultanate | Furusiyya (horsemanship) | about 1300 | Cavalry strength and speed |
| Safavid Persia | Carpet workshops * | about 1405 | Fabric, silk, tariffs |
| Morocco | Fine leather tanning * | about 1100 | Clothing, livestock, tariffs |
| Songhai | Niger river fleet | about 1468 | Transport |
| Ethiopia | Highland plough farming * | about 500 BC | Grain, income |
| Kongo | Raffia cloth weaving | about 1500 | Fabric, income |
| Ming China | Gunpowder * | about 850 | Firearms, gunpowder, cannon |
| Joseon Korea | Metal movable type * | 1403 | Research, paper |
| Japan | Tatara steelmaking | about 575 | Steel, arms |
| Ayutthaya | Deep-water rice * | about 1350 | Grain |
| Vijayanagara | Crucible steel (wootz) * | about 300 BC | Steel, arms, tariffs |
| Delhi Sultanate | Persian wheel irrigation * | about 1200 | Grain, cotton, sugar |
| Aztec Triple Alliance | Chinampa farming | about 1325 | Grain, income |
| Inca Empire | Royal road and relay runners | about 1450 | Transport, administration, infantry speed |

### Regional knowledge

| Technology | Known at the start by |
| --- | --- |
| Printing press | Venice, France, Austria, Castile and Aragon, England, Poland-Lithuania, Portugal, Denmark |
| Porcelain | Ming, Joseon |
| Terrace farming | Inca, Ayutthaya, Ming |
| Qanat irrigation | Safavid Persia, Morocco |
| Saharan caravans | Songhai, Morocco, Mamluks |

An exclusive head start sometimes simplifies history. Gunpowder, for example, was invented in China centuries earlier but by 1500 was already used across Europe, the Ottoman Empire and much of Asia. Such entries are marked `ahistorical: true`, and the encyclopedia explains the real story.

The janissary corps needs special care. Its men were taken as boys from Christian families and were legally slaves of the sultan. The entry says so plainly, and in the game the technology only improves ordinary infantry.

## Historical events

Each event has a date window, conditions, choices and effects. Task P9-04 writes them in small batches.

| Window | Event | Effect idea |
| --- | --- | --- |
| 1501–1510 | Portuguese voyages to India | Reveals sea routes; spice competition |
| 1511 | Fall of Malacca | Strait trade contested |
| 1517 | Protestant Reformation | Unrest, choice of confession, new causes for war |
| 1519–1521 | Fall of Tenochtitlan | Crisis for the Aztec player with real ways to survive |
| 1519–1522 | Magellan-Elcano voyage; Battle of Mactan | Pacific route; resistance in the Visayas |
| 1545 | Silver at Potosí | Silver supply, inflation, forced labour described |
| 1565–1815 | Manila galleon trade | Trans-Pacific route |
| 1571 | Lepanto | Mediterranean naval crisis |
| 1592–1598 | Imjin War | Japan, Korea and Ming conflict; turtle ships |
| 1600–1602 | English and Dutch East India companies | Chartered company institution |
| 1618–1648 | Thirty Years' War; Westphalia | Coalition war; congress |
| 1644 | Ming-Qing transition | Major stability test for China |
| 1756–1763 | Seven Years' War | Alliance obligations tested worldwide |
| 1776, 1789, 1791 | American, French and Haitian revolutions | Colonial unrest, reform choices |

An event happens at most once unless its data says otherwise. It may ask its first actor to choose, with a time limit in real hours, because a short match gives a year only half an hour. Without an answer the default applies. The conditions and effects that exist are in [content/README.md](../../content/README.md#events).

Every row above is in `content/events`, the last one as three events and the Thirty Years' War and Westphalia as two. The rules for them:

- **The default is history**, or the nearest that the choices have to it.
- **Effects are small,** so that an event colours a match but does not decide it: at most 100 ducats or 10 units of a good change hands, 25% of a stock is lost, or 3 units join.
- **Forced labour and slavery never pay.** The choice for them costs the nation more than the other one, or brings nothing.
- **Not yet:** unrest, sea routes, inflation, institutions and confessions have no effect of their own, so the text tells of them and something near stands for them. See [#125](https://github.com/dobizz/imperyalismo/issues/125).

Who sees an event and how it is answered is under [Historical events](gameplay.md#historical-events) in the gameplay design.

An event applies only if its actors still exist and its conditions hold. A nation without land no longer exists. A well-run nation can avoid a historical disaster.

## Basic audio and visual assets

The first releases use simple placeholders: flat-colour hex tiles, one silhouette per unit class, heraldic colours, interface icons, four marks for fights, about 14 sound effects and 2 period-style music loops. There is no recorded video; key events use a still image with text.

- `web/public/assets/manifest.json` maps logical names such as `unit.cavalry.idle` to files. Code uses logical names only, so final art can replace placeholders without code changes.
- `make assets` draws the placeholders from code in `web/scripts/assets`: SVG for visuals and WAV for sounds, about 1 MB in all. Nothing was downloaded.
- Unit shapes and the shield are white with a dark outline. The game multiplies the shield by a colour from `heraldry.colours`, which has one for each of the 16 seats, and draws the unit shape on it in white.
- The 16 colours can be told apart with each kind of colour blindness, and each seat has a letter as well. New art and cosmetics must leave both as they are and in sight. See [nations without colour](architecture.md#nations-without-colour).
- `web/src/game/sound.ts` plays sounds by logical name, starting with the player's first click or key press, because browsers block sound before. Volume and mute are saved in the browser. A sound of the match plays only if its source is in the player's current view.
- Every file has an entry in `web/public/assets/LICENSES.md` with source, author and license. Allowed: original work, CC0, and CC BY with credit. Nothing may come from Imperialism II or Red Alert.
