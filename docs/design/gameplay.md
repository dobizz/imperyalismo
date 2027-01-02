# Gameplay

Imperyalismo is a real-time strategy game about running a nation from 1500 to 1800. Imperialism II inspires its economy; all names, art, text and code must be original.

Numbers here are starting values. They live in `content/balance/` and are tuned by simulation, not in code.

## Design pillars

1. **Three equal paths.** Economy, diplomacy and military each win games.
2. **Growth has a cost.** Land without food, administrators and garrisons makes a nation weaker.
3. **Life goes on.** A nation keeps working, sensibly, while its player sleeps.
4. **Information is a resource.** Scouts, envoys and spies matter because the server hides everything else.
5. **History first.** Names, places and events are real and sourced.

## The core loop

Explore and prospect → connect resources → feed workers → make goods → sell, build or arm → negotiate or fight for more → govern what you gained.

## Map

- The real world on a hex grid, 360 × 150, wrapping east to west. About 460 land provinces and 60 sea zones.
- Terrain: plains, farmland, forest, jungle, hills, mountains, desert, tundra, swamp, coast, ocean.
- Each province has one town, one culture, and up to 8 building slots.
- Geography is fixed. Deposits vary by match: see [world-and-history.md](world-and-history.md).

## Economy

### Goods

| Tier | Goods |
| --- | --- |
| Food | Grain, fish, livestock |
| Raw | Timber, wool, cotton, iron ore, copper, tin, coal, sulfur, saltpeter, horses |
| Regional | Spices, sugar, tea, coffee, cacao, tobacco, silk, furs, porcelain clay |
| Precious | Gold, silver, gems |
| Materials | Lumber, fabric, paper, iron, bronze, steel, gunpowder |
| Finished | Tools, furniture, clothing, arms, cannon, refined sugar, porcelain |

Example recipes, per workshop per economy tick: 2 timber → 1 lumber; 2 wool or 2 cotton → 1 fabric; 1 iron ore + 1 coal → 1 iron; 1 copper + 1 tin → 2 bronze; 2 saltpeter + 1 sulfur + 1 coal → 3 gunpowder. The other recipes, and the cost of each building, are in `content/buildings/`.

- Food, raw, regional and precious goods are extracted from the land or sea. Materials and finished goods are made in workshops. One building is one workshop.
- Grain, fish, livestock, timber and wool come from any suitable terrain or coast. Every other extracted good needs a deposit. A start that lacks food or timber gets a deposit of it, where its building may stand on any terrain.
- Gold and silver become money. Spices, tea, coffee, cacao, tobacco, silk, furs, gems, furniture, clothing, refined sugar and porcelain are luxuries.
- A logging camp costs only money, and other extraction buildings cost only money and timber, so a nation without goods can always start again.

### Start

The match gives every nation the same rules, not the same amounts. The numbers are in `content/balance/economy.yaml`.

- Every land province has people, also where no nation of the match rules: 8 units in a capital and 4 elsewhere. They start as laborers.
- A nation has farms, pastures or fisheries for 125% of what it eats, as far as its land and labour allow, and one logging camp if it owns a place for one. They are spread over its provinces, with at most 4 buildings in each.
- It has 1,000 ducats, 100 timber, grain for 2 hours, and paper for the research of one technology, even the dearest: 56, 112 or 240 in a match of 7, 14 or 30 days. After that it needs a paper mill or trade.
- Its provinces have the [links](#transport) that they need: roads where own land leads to the capital, and ports where only the sea does. A province that a river links needs neither. A link takes a building slot and costs upkeep like any building.
- A nation that would be [overextended](#governance-the-brake-on-fast-expansion) has the governor's seats that bring it to 0%. They go one per province and round, the capital first and then by ID, at first only where another slot stays free. In 1500 that is 13 of the 24 nations, from 1 seat to 12 for Ming China. Their upkeep comes out of the same taxes, and no nation starts with a loss.

### Production

- Labour stays in its province. Food gets it first, then other extraction, then workshops, each in the order in which the buildings were finished.
- With too little labour or input a building makes a smaller share, in steps of a thousandth. Inputs are rounded up and outputs down.
- A workshop with several recipes runs the one that it can run most of, or else the first in the content.
- Outside the capital, a building makes only what can be [carried](#transport), and uses labour and inputs only for that share.
- A building needs suitable land somewhere in its province, not a hex of its own. Each deposit has room for one building.
- Nobody works in a province without an owner.

### Construction

- Each province has one queue. It is worked on from the front, one building at a time. Buildings and queue together fill at most the 8 slots.
- When a building reaches the front, its whole cost is set aside. If the nation lacks any part, the queue waits, and nothing is taken.
- Queues can be reordered at any time. Work that has begun keeps its progress and waits for its next turn.
- Cancelling gives back the part of the cost for the work that is not done, rounded down: everything before the work starts, half of it halfway.
- If a province changes owner, its queue is cancelled and the nation that paid gets the refund. See [Changing hands](#changing-hands).

### Prospecting

Minerals are hidden until a nation **surveys** the province. The numbers are in `content/balance/economy.yaml`: a survey costs 100 ducats and takes 30 minutes.

- A nation orders a survey of a province that it owns, one at a time for each province. It costs only money, so a nation without goods can always prospect.
- Like a building, it waits until the nation can pay, then its cost is set aside, and it rests while the nation is insolvent. Buildings and training are paid first in each economy tick. The money counts as construction in the flows.
- Cancelling gives back the part of the cost for the work that is not done, rounded down. If the province changes owner, the survey is cancelled and the nation that paid gets the refund.
- When it ends, the nation knows every deposit of the province for good, also after it loses the province. Nobody else learns anything: not a later owner of the province, and not an ally. A survey that finds nothing says so.
- A nation cannot survey a province again. Its owner also knows the deposit under a building that stands there, such as a mine in a conquered province.

### Transport

Goods count only when they reach the national stockpile, which is in the capital. Capacity comes from wagons and merchant ships. A [blockade](#blockade) closes the way through a port, so an overseas colony depends on a navy.

A nation uses only the provinces that it owns and that are not [occupied](#occupation). Two of them are linked in one of three ways:

- **Road:** they are neighbours and both have a road. The capital counts as having one.
- **River:** they follow each other on a navigable river or canal. No building is needed. The rivers are in `content/map/rivers/`.
- **Port:** both have a port that is not blockaded, on the same body of water. A lake is a body of its own.

A province is **connected** if a chain of links leads to the capital. The capital needs a port, or a road or river to a province with one, to use the sea. Of several ways, one by land alone is preferred, then one by sea alone. A nation that has lost its capital, or whose capital is occupied, has no connections. A nation may [move its capital](#moving-the-capital).

**Capacity** is one pool for land and one for sea, per nation and economy tick. The numbers are in `content/balance/economy.yaml`.

| Pool | Holds | Each carries |
| --- | --- | --- |
| Land | 4 wagons for the nation, and 1 for each road | 10 goods |
| Sea | 1 coaster for each port, and every merchant ship unit with nobody [aboard](#navy) | 50 goods |

Every road and port of the nation counts, also one that is cut off or blockaded, but not one in an occupied province.

- What is carried is what extraction buildings and workshops make outside the capital province. A way by land uses land capacity, a way by sea uses sea capacity, and a way that needs both uses both.
- The inputs of workshops, food for people, building materials and taxes are not carried.
- Provinces have no stores. What cannot be carried is not made, so nothing is lost.
- Capacity goes first to food, then to other extraction, then to workshops. Within one of these steps, if it is short, every building that needs a pool gets the same share of it.
- A [blockade](#blockade) stops everything through the port of a province. The rules of war set and lift it. No command of a player does.

### Labour and population

- Population is counted in units. Everybody works. Each unit eats 1 food per economy tick, any kind of food, from the national stockpile.
- Workers are laborers (1 labour), artisans (2) or masters (4). Artisans and masters also consume luxuries. Without them they do no more than laborers.
- If a nation has too little food, all its provinces get the same share of what they need. The effects below are in proportion to the share that is missing.
- **Hunger** is counted per province in economy ticks:

| Stage | Begins after | Effect without any food |
| --- | --- | --- |
| Hungry | 1 tick | 40% of labour is lost |
| Rioting | 4 hours | 70% of labour is lost, and the province pays half its taxes, whatever share is missing |
| Starving | 12 hours | As rioting, and 5% of the people die per governance tick, down to 1 unit |

- One tick with enough food makes up for four ticks of hunger, so a province recovers through the same stages within 3 hours. Labour returns as soon as the people are fed.
- **Growth:** a calm province grows by 1% per game year. The births of a nation are limited to the people that its food surplus of the last hour can feed. New people are laborers.
- **Training** is an order per province: how many laborers become artisans, and artisans masters. It costs paper and money. A province trains at most one worker of each kind per economy tick, and waits while the nation cannot pay or is insolvent, or while the province is hungry.

### Money

Income: taxes, tariffs, exports, precious metals, tribute. Costs: army, navy, administrators, buildings, subsidies, interest. The currency is the **ducat**.

### Market

A world market matches buy and sell offers once per economy tick. Offers carry good, quantity, limit price and permitted partners.

- Goods or money are **escrowed when the offer is posted**, so nobody can sell what they lack.
- Best price wins. Ties go to the better trade relation, then the older offer.
- Goods then physically travel. At sea an enemy can [capture](#raiding) them.
- Embargoes and tariffs apply per partner.

The numbers are in `content/balance/economy.yaml`.

**Offers:**

- An offer is for whole units of one good. Its limit price is in thousandths of a ducat per unit. A nation has at most 20 open offers. They do not expire.
- Cancelling gives back what is left. What a buyer does not have to pay comes back with each trade.
- A nation in debt cannot post an offer to buy. When it becomes insolvent, its offers to buy are cancelled and the money comes back. The same goes for a nation in [default on a loan](#loans-and-subsidies). A nation that has no province or is [bankrupt](#solvency) does not trade: all its offers are cancelled.

**Matching** comes after production, food and upkeep, and before recruiting. For each good:

1. The highest buy limit goes first, then the seller that is cheapest for that buyer, tariff included.
2. Then the better relation, then the older offer. Offers that arrived in the same economy tick are equally old.
3. Offers that are still equal share in proportion to their quantities, rounded down. The units that are left go round one by one, larger offers first, then in an order of nations that changes every tick. So it never matters which of them arrived first.

The price is halfway between the buyer's limit and the least that gives the seller its limit after the tariff, rounded down. Nobody ever trades on worse terms than its limit, and nobody trades with itself.

**Tariffs:** the importing nation sets one for each partner, from 0% to 50%. Without a setting it is 10%, and a trade agreement caps it at 5%. It is taken out of what the seller receives, rounded down, and goes to the treasury of the importer. A seller's limit is what it receives after the tariff, and a buyer's limit is what it pays with it. Some technologies add to it: the bonus is a percentage of the tariffs of that minute, and at most 0.4% of the average income for each 1%. That keeps two nations from making money by selling to each other at any price.

**Embargoes:** a nation can close trade with another and open it again, with 12 hours between two changes for the same partner. While either side has closed it, their offers do not match and they do not see each other's. Cargo under way still arrives. Closing trade harms the relation; opening it does not mend it.

**Cargo:** the seller is paid at the match, and the risk is the buyer's.

- Goods go from capital to capital by the quickest way: 1 hex of land or 4 hexes of sea a minute, rounded up to whole minutes. Between capitals of 1500 that is 3 to 70 minutes. Only the terrain counts, not borders, units or roads, so the time tells nothing that is hidden. It uses no transport capacity.
- A nation that has lost its capital trades from the first of its provinces. When a capital [moves](#moving-the-capital), cargo under way keeps its way and its time.
- At sea an enemy of the buyer can [capture](#raiding) the cargo. The seller keeps the payment and the buyer loses the goods.
- If the buyer is out of the game when its cargo arrives, the goods are lost.

**What players see:** offers that they may take part in, with good, side, quantity, price and nation. Their own offers, cargo, tariffs and embargoes, and those of others against them. The latest 20 raids that took their cargo or that they made. The average price and the volume of each good per hour for 48 hours, counting only trades between two offers that were open to everyone. An offer for certain partners is shown to them alone, and they do not learn who the others are.

**While no price is known** from the 48 hours, the form for an offer and the page of prices name the reference price of the good: the fixed number that the [scores](#score) count and that a [liquidation](#solvency) starts from. It tells a new nation whether a unit is worth 0.2 or 20 ducats. The screen says that it is a value of the rules and no market price, and fills in nothing. While nobody has traded a good, bots and minor nations ask about that much, and in trials the first open trades of bots were at 1.1 to 1.5 times that price. It is the same in every match, so it says nothing about this one. Once a price is known, that is shown instead.

**Changing an offer** cancels it and posts a new one, so it loses its place among offers with the same price. If the new one is refused, the old one is gone all the same, and the screen says so.

### Solvency

| Stage | Trigger | Effect |
| --- | --- | --- |
| Solvent | Treasury at or above 0 | None |
| In debt | Below 0, within the credit limit | Interest each governance tick |
| Insolvent | Credit limit exceeded | No recruiting or building, morale falls, creditors are told |
| Bankrupt | Insolvent for 24 hours without a break | [Liquidation](#liquidation), and elimination if that is not enough |

Credit limit is 24 hours of average income, adjusted by reputation. Exits from insolvency: sell provinces, take a bailout, cut the army, or [become a vassal](#vassals-and-annexation) of a nation that pays for it.

A **bailout** is any payment, subsidy or [loan](#loans-and-subsidies) from another nation. An insolvent nation can propose and accept like any other. The money pays its debt first, at the next economy tick, and as soon as the debt is within the credit limit the nation builds and recruits again. If it falls back, the 24 hours to bankruptcy start anew. Loans and gifts are not income.

- Taxes come in and upkeep goes out every economy tick. A nation borrows only for what it cannot avoid: upkeep and interest. Everything that a player orders waits until the money is there.
- Money that a nation in debt has left pays back the debt first.
- Average income moves by a 24th towards the income of each new hour. It counts taxes and coins, not loans and gifts.
- The credit limit changes by 1% for each point of reputation above or below 70, where every nation starts.
- Work on buildings rests while a nation is insolvent, and its [offers to buy](#market) are cancelled.
- Interest is rounded up.

#### Liquidation

In the economy tick in which a nation goes bankrupt, what it has is sold by itself, before anything else can happen to it:

1. All its open offers are cancelled, so what was set aside for them comes back. Money that comes back pays debt.
2. The goods in its national stock are sold at the market price until the debt is paid: first everything that nobody eats, then food, each in the order of the keys of the goods. Only whole units are sold, no more than it takes, and the nation gets no more money than it owes.
3. If the debt is paid, the nation goes on at a treasury of 0 as a solvent one, and the 24 hours start anew the next time. If not, its goods are gone, the rest of the debt is written off, and the nation is [eliminated](#elimination).

- **The price** is the average of the last hour in which the good was traded between offers that were open to everyone. If nobody has traded it yet, a reference price counts, which is about what the good costs to make. No more than 300% of the reference price counts, or one unit that two friends trade at a fantastic price would pay any debt.
- **Not sold** are land, buildings, units, and what is set aside for construction, recruits, training and proposals. The [reserves](#offline-play-standing-orders) of the nation do not bind the liquidation.
- The goods leave the match and the money comes from outside it. No other nation buys them, and the price does not move.
- The player gets an alert and a line in the [report](#while-you-were-away). The budget shows the time until it happens and warns of it.

The numbers are in `content/balance/liquidation.yaml`.

## Governance: the brake on fast expansion

Each province adds **administrative load**. The nation has **administrative capacity**.

```text
load(province) = 10
               + 1 per population unit
               + 1 per 5 hexes to the capital (sea routes count half)
               + 10 if conquered or colonised less than 24 hours ago
               + 5 if the culture is not accepted
capacity       = 100 + 25 per governor's seat + technology and institution bonuses
overextension  = max(0, load - capacity) * 100 / capacity        (percent)
```

| Overextension | Tax efficiency | Unrest per hour | Army upkeep |
| --- | --- | --- | --- |
| 0% | 100% | 0 | 100% |
| 25% | 75% | +2 | 112% |
| 50% | 50% | +5 | 125% |
| 80% or more | 20% | +8 or more | 140% or more |

These follow `tax = max(20, 100 - o)`, `unrest = o / 10` rounded down, and `upkeep = 100 + o / 2` rounded down. The numbers are in `content/balance/governance.yaml`.

**Load** is counted in whole points, and each part is rounded down:

- **Population:** whole units only.
- **Distance:** in hexes along the way that the goods of the province [take](#transport) to the capital. Of several ways of that kind, the shortest counts. A step by road or river is as long as the distance between the two towns. A sea stretch is as long as the way of a ship from coast to coast, and counts half. A province that is cut off or blockaded is measured in a straight line from town to town, all of it as land. A nation that has lost its capital measures in a straight line from the first of its provinces, from which its [trade](#market) goes too.
- **New:** a province that the nation got during the match, for 24 hours. What it held at the start is not new.
- **Culture:** for now a nation accepts only its own main culture. Institutions may widen this.

**Capacity** counts every governor's seat in a province of the nation, also one that is cut off, but not one that is [occupied](#occupation). The load of an occupied province stays.

**Effects:** tax efficiency and army upkeep follow the current overextension in every economy tick. Taxes are first cut by [hunger](#labour-and-population), then by overextension, and rounded down. Army upkeep means soldiers and ships, not buildings or civilians, and is rounded up.

**Unrest** is a number from 0 to 100 in each province with an owner. Once a governance tick it rises by the number in the table, and where nothing raises it, it falls by 5. Hunger does not raise it.

**Rebellion:** a province whose unrest reaches 100 then belongs to nobody. A nation loses at most one province per governance tick, the one with the greatest load, and of equal ones the one with the lowest ID, because each loss lowers the load. The others wait at 99. The capital never rebels: its unrest stops at 99. An occupied province does not rebel either: its unrest stands still until the occupation ends.

Population adds load, so a nation that only grows slowly becomes overextended. A typical nation has room for about 30 game years of growth at the start and reaches 10%, where unrest begins, after about 60: about 18 and 36 hours of a 7-day match, if its food lasts.

### Moving the capital

A nation can move its capital to another of its provinces, also after the old one was lost or occupied. The numbers are in `content/balance/economy.yaml`.

- **Cost:** 500 ducats, as much money as a governor's seat, and 12 hours, as long as the siege of a capital takes at the least. So moving is no quick way out of a siege.
- **Payment:** like a building, the move waits until the nation has the whole cost, which is then set aside at once, and it rests while the nation is insolvent. The cost is charged one time, and counts as construction.
- **Refused:** a province that the nation does not own, one that is [occupied](#occupation), and the present capital. There is one move at a time, so the same order again is refused and costs nothing. A province under siege is allowed.
- **Cancelled:** by the nation at any time, and at once when the province is occupied or [changes hands](#changing-hands), whatever the reason. The nation gets back the part of the cost for the work that is not done, rounded down. Losing the old capital does not cancel a move.
- **Until it ends nothing changes.** Then the new capital counts for everything: [connections](#transport), the distance in the administrative [load](#governance-the-brake-on-fast-expansion), [trade](#market), [supply](#supply), rebellion, the time of a [siege](#sieges), also one under way, and the price of a province in a [peace conference](#peace-conferences).
- **The old capital** becomes a province like any other. It keeps its people and buildings, and does not become the capital again when the nation wins it back.
- **Who knows:** nobody else is told of a move, nor where a capital is now. What others can still conclude is in [anti-cheat.md](anti-cheat.md#what-a-move-of-the-capital-shows).

Bots never move their capital, and a [caretaker](#the-caretaker) neither starts nor cancels a move.

### Changing hands

Whatever makes a province change owner, the same happens. Its people and buildings stay, and so do the units there, unharmed. What the old owner ordered there is cancelled: construction, recruitment, training, survey and a [move of the capital](#moving-the-capital) there. What was set aside goes back to that nation as when it cancels, and recruits go home. The new owner starts without unrest, and the province is new to it. A province that falls to nobody has no hunger left, because no stockpile has to feed it. A new owner ends the [occupation](#occupation) of a province and every [siege](#sieges) of its town.

A province changes owner after 48 hours of [occupation](#occupation). Borders, a garrison in proportion to visible neighbouring forces, whose lack adds unrest, raids by minor nations on such provinces, and spies who incite unrest are later additions.

**Balance check:** a bot that expands as fast as possible must score worse at the end than one that keeps overextension under 25%. This is automated in task P8-08.

## Diplomacy

Relations run from -200 to +200 per pair. **Reputation**, 0 to 100, is public and falls when a nation breaks its word.

- Relations start at 0 and are the same in both directions. Reputation starts at 70.
- Both are the sum of their **causes**, such as an alliance, a broken treaty or a refused call. Players see each cause with its points.
- Causes fade: each loses 1 point per hour in a relation, and 1 point per 4 hours in a reputation. Points beyond a limit are lost.
- The causes and their points are in `content/balance/diplomacy.yaml`.

| Agreement | Effect |
| --- | --- |
| Embassy | Each side sees rough figures about the other; required for trade agreements and embargoes |
| Trade agreement | Lower tariffs, and with them better matching |
| Non-aggression pact | War requires 12 hours' notice |
| Defensive pact | The same, and partners are called when attacked |
| Alliance | The same, and partners are called to every war; shared vision and passage |
| Vassalage | Tribute for protection; the vassal keeps its economy, see [Vassals and annexation](#vassals-and-annexation) |
| Royal marriage | Relation bonus and succession claims; only where historically practised |
| Embargo | Closes trade with a third nation |
| Loan or subsidy | Money or goods on a schedule |

- Proposals can combine terms: "alliance + 500 grain now, for an embargo on Venice". Accepting executes every term at once or none.
- What a nation gives is set aside as soon as it agrees: the proposer's part with the proposal, the other part with the acceptance. A proposer is never told that the other side could not pay.
- A proposal can be answered with other terms, declined or withdrawn, and lapses after 24 hours. A nation has at most 10 open proposals, two nations at most 10 treaties in force, and a treaty at most 8 terms.
- A payment is due at once or up to 7 days later. Breaking the treaty stops the payments that are not yet due and counts as a broken word. Meeting an obligation of 24 hours or more earns trust when the treaty ends.
- A **subsidy** or a **loan** is paid in instalments, see [Loans and subsidies](#loans-and-subsidies).
- A **technology** in a treaty is taught as soon as the treaty is signed, and the giver keeps it. Its year must have come, the giver must know it, and the receiver must know its prerequisites but not the technology itself. Each side is told only what it can see in its own nation: if the reason lies with the other nation, the proposer sees an open proposal, as with a payment that is not covered.
- An **embassy**, a **trade agreement** and an **embargo** on a third nation each last the whole hours that the proposal names, from 24 to 720, and end by themselves. Until then a treaty with one can be broken like any other. Kept to the end, it earns trust, for the sides that it bound: both, or for an embargo those that promised it.
- A trade agreement and an embargo need an embassy between the two, in force or in the same proposal. Payments and technologies do not. What was signed under an embassy stays when the embassy ends. Two nations can have one embassy and one trade agreement at a time: a second is refused until the first has ended.
- An **embassy** works in both directions. Opening it helps the relation of the two. Each then sees of the other: provinces, population, money (0 for a nation in debt), income per hour, soldiers (units on land) and warships. Civilians and merchant ships do not count. Every number is rounded to one significant digit, and all are taken once an hour, so a new embassy shows nothing until the next hour.
- A **trade agreement** limits the tariffs of both to 5% of what they buy from each other, whatever they have set; what they have set counts again afterwards. That is all of the better matching: a lower tariff makes more offers fit, and there is no rule besides.
- An **embargo** on a third nation closes the trade of the side or sides that promise it with that nation, like their own embargo. Their own setting stays as it is and counts again afterwards, so the end of the term lifts no embargo that they set themselves. While bound, opening trade changes only the own setting. The relation of each promising side with the third nation falls once, at the signature. The third nation sees the closed trade and that an embargo is the cause, but not with whom it was agreed. Against a trade agreement in another treaty, the embargo wins.
- A **non-aggression pact**, a **defensive pact** and an **alliance** are mutual and last like an embassy. See [Pacts and alliances](#pacts-and-alliances).
- [War](#war-and-peace) needs a cause (border dispute, broken treaty, claim, defence of an ally). War without one costs reputation and stability.
- **Messages:** players can write to everyone in the match or to one nation, up to 500 characters, and mute a nation. See [Chat](architecture.md#chat).
- [**Peace conferences**](#peace-conferences) divide gains by war contribution, so a war is settled by negotiation.
- [**Minor nations**](#minor-nations) are computer-run. They can be courted with trade and subsidies until they join peacefully, or conquered at a reputation cost.
- [**Congress:**](#congress) every 25 game years, the nations of players vote on an embargo, a claim or a condemnation. Votes depend on reputation and relations.

### Pacts and alliances

There are three pacts: a **non-aggression pact**, a **defensive pact** and an **alliance**. Each includes those before it. A treaty has at most one, from 24 to 720 hours long, and needs no embassy. Two nations can replace a pact with a closer one, but a pact that is included in one that they have is refused. Two nations at war can sign one only in the same treaty as their peace.

#### Notice

- A declaration of war on a nation with which one has any of the three only gives notice. The war starts by itself 12 hours later. Both sides see the notice and its end, and nobody else does.
- A notice cannot be taken back or given twice. It lapses when the two sign a pact, are at war for another reason, or make peace, and when one of the two is [eliminated](#elimination).
- The notice ends the pacts between the two at once. A non-aggression pact ends honourably, and the rest of its treaty goes on. A treaty with a defensive pact or an alliance counts as broken by the one who gave notice, with one penalty for all of them together.
- Whoever breaks a treaty with a pact by command, or loses a pact by refusing a call, still owes notice for 12 hours from then. A declaration in that time starts the war when the 12 hours are over. The other side owes none.
- Everything else that a declaration does happens when the war starts. Whether there is a cause is judged then too.

#### Calls to arms

- When a war starts, the nation that was attacked calls all its partners with a defensive pact or an alliance. Then the attacker calls its allies.
- Nobody is called that is eliminated, is at war with the enemy already or has a truce with it.
- A called nation has 24 hours to join or refuse. Silence is a refusal.
- **Joining** starts a war with the enemy at once, like a declaration. The defence of an ally is a cause, so the war costs no reputation and no unrest, and an honoured call earns trust. If the nation has a pact with the enemy, it gives notice instead, and the call counts as honoured right away. Such a notice lapses when the war of every partner that it was given for is over.
- **Refusing** costs relation and reputation, and ends the defensive pact or alliance with the caller. The rest of the treaty goes on, and nothing counts as broken on top.
- A call does not bind, so that refusing costs and ends nothing, if the caller started the war without a cause, or if the called nation has a pact with the enemy too. This is decided when the call is made. The called nation is told whether it binds.
- A call lapses without cost when the war between the caller and the enemy ends, when the pact ends in another way, or when the called nation is at war with the enemy anyway.
- **Chains:** whoever joins is an attacker like any other, so its own allies are called, and the partners of the enemy too. This always ends: only the start of a war makes calls, and each call that is joined adds a war between two nations that had none.
- A peace is between two nations. Leaving a war that one has joined costs nothing.

#### Passage

- The land and towns of an ally count as one's own for [supply](#supply), [repair](#navy), [morale, retreat and rally](#rout-and-rally), and as a garrison in a [siege](#sieges). For all but the siege, what counts is what the nation itself last saw the ally hold.
- When an alliance ends, units stay where they are and lose this.
- Allies cannot attack each other. Borders stop nobody, at peace or at war, allied or not. That is a deliberate choice: an army at a border, or beyond it, is a threat that the neighbour has to watch, as in history.

#### Shared vision

- While an alliance holds, each of the two sees at every moment all hexes that the other sees by its own units, provinces and towns, as if with its own eyes. No other pact shares sight.
- **What follows:** a nation can attack, chase and strike what its ally sees, and its units react to it. Land that an ally shows becomes explored and is remembered like any other.
- **Not passed on:** what the ally sees only through another ally or a spy, what it only remembers, and the land that it explored in the past. An ally's own units and provinces look like those of any foreigner in sight, so nobody learns its orders, supply, exact strength, passengers, stock or deposits.
- **Start and end:** sharing starts with the tick in which the alliance is signed, and stops with the tick in which it ends, whatever ends it. What only the former ally sees is then remembered as it was last seen, and units that went after somebody there have [lost their target](#orders-and-stances).

### War and peace

War is between two nations and mutual. A nation declares it, and it counts from the tick in which the command runs, or from the end of the [notice](#pacts-and-alliances) that a pact requires. A declaration is refused against an unknown nation or oneself, during a war between the two, and during their truce. Who is at war with whom is public.

- **Cause:** the server decides whether the declarer has one, only from what the declarer knows:
  - the other nation broke a treaty with it, defaulted on a loan from it or had a spy caught by it, in the last 168 hours;
  - the other nation owns a province that the declarer owned at the start of the match, or lost to it by occupation, as far as the declarer knows.

  The nation is told beforehand against whom it has a cause, and the client asks before it declares, with the cause and the cost. The defence of an ally is a cause for whoever joins by a [call](#pacts-and-alliances). Border disputes are not causes yet.
- **Without a cause** the declarer pays with relation and reputation, and unrest rises by 10 in each of its provinces that can rebel and is not occupied.
- **Treaties:** all treaties between the two end as broken by the declarer, loans included, with one reputation penalty for all of them together. Open proposals between them lapse, and what was set aside goes back.
- **Trade:** nations at war do not trade with each other, like an embargo from both sides. Their own settings stay as they are.
- **Proposals:** between nations at war, only a treaty with **peace** in it can be proposed or accepted. Peace can be combined with other terms, such as a payment, and appears at most once in a treaty. It is refused between nations that are not at war.
- **Peace** ends the war with the signature. It ends every occupation of the one by the other, so the land goes back to its owner, every siege between them and their orders to attack each other. A **truce** of 48 hours follows, in which neither can declare war on the other. Other open offers of peace between them lapse. A promised instalment follows the usual rules.
- **Elimination:** the wars that others have with a nation that is [eliminated](#elimination) with land left go on, and it accepts peace like any minor nation. Without land they end.

The numbers are in `content/balance/diplomacy.yaml`.

### Peace conferences

A conference lets those who are winning a war against one nation settle it together, each in proportion to what it did. The losing nation can agree, refuse or stay silent. The fighting goes on meanwhile. A peace by treaty between two nations stays possible at any time.

**War points:** each war between two nations keeps two numbers, what each side has achieved against the other, from 0 to 100. The **balance** of a side is its own points less those of the other.

- A **unit** that is destroyed in a fight gives 1 point for each 100 ducats of its public price, or part of them, and at most 5. Every nation that struck it in the round in which it fell gets all of these points, if the owner of the unit could see who struck. Units aboard a ship that sinks, and those that starve or are disbanded, give none.
- A **town** that falls gives 10, and the capital 30. The points go back when the nation no longer holds the town. After the [transfer](#occupation) they stay, unless the enemy itself takes the town back. A nation that takes a province of its own back that it had lost by a transfer gets points like for any other town. Freeing an occupied town gives none.
- What goes beyond 100 is lost. The points end with the war.

**Opening:** a nation can open a conference on an enemy when their war has lasted 12 hours, its balance is at least 10, and none on that enemy is open or was refused in the last 24 hours. It lasts 24 hours. All who are at war with the enemy are told. Each of them with a positive balance can take part by making demands, also with an empty list. The nation that opened it takes part in any case.

**Demands:** each participant has one list, which it can replace as a whole until the end: at most 10 provinces that it knows as the enemy's, and an amount of money. The list may not cost more than its balance.

| Demand | Points |
| --- | --- |
| A province | 20 |
| The capital | 60 |
| Either, if the participant occupies it now or owned it at the start of the match | half |
| Either, if a [Congress](#congress) has recognised the claim of the participant to it | a quarter, rounded up |
| Money | 1 for each 100 ducats or part of them |

- **Several want the same province:** it goes to the one that occupies it, else to the one with the higher balance, else to the one that comes first in the match. Who does not get it pays nothing for it at the end, but the list must fit the balance with it.
- All participants, those who could join and the enemy see all demands, their cost and who would get what.

**The answer** of the losing nation:

- **Accept:** everything happens at once. The provinces change owner, the money is paid, and it has peace with each participant as by a treaty. It accepts the demands that it saw: if they have changed since, the answer is refused. If it cannot pay, or is in default on a loan, nothing happens, and only it is told.
- **Refuse:** the conference ends without a result and the war goes on. Nobody can open another on this nation for 24 hours.
- **Silence** until the end has a fixed meaning: it has peace with every participant, and only the demanded provinces that the participant occupies at that moment change owner. No money is paid.

**The settlement** looks at the balances, owners and wars of its own moment:

- A participant that has made its own peace or is eliminated falls out. If nobody is left, the conference lapses and the wars go on.
- A demand for a province that is no longer the enemy's falls away. Then the demands of a participant are dropped from the last one on until the rest fits its balance. Money counts as the last, and is dropped as a whole.
- The enemy keeps one province. If it would lose all, the last demand of the participant with the lowest balance is dropped, and of equal ones that of the nation that comes last in the match.
- The peace returns all other occupied land in both directions. A nation at war that did not take part stays at war, but if it occupies a province that is given away, that occupation ends.
- Relations change as after a peace by treaty. Reputation does not. Unrest and load follow the rules for [changing hands](#changing-hands). Provinces lost by silence are a cause for a later war like those lost to an occupation. Those that were signed away are one only if the nation owned them at the start of the match.

If the losing nation is [eliminated](#elimination) with land left, a conference on it goes on, and its silence counts. Without land, it ends with the wars.

The numbers are in `content/balance/diplomacy.yaml`.

### Minor nations

A minor nation has land but no player. Most have had none since 1500: every minor nation of the content is in every match, at most 47. A nation that is [eliminated](#elimination) with land left becomes one too, with some differences that are [below](#a-nation-without-its-player). Nobody can choose, play, rank or write to one, and it counts as a player nowhere. A match that was saved before there were any goes on without them.

**Knowing one:** a minor nation of 1500 exists for a player once the player knows any land of it, and from then on. Until then, every command that names it gets the same answer as for a nation that is not there.

**Its land** has farms and roads, so that a new owner takes it over in a sound state, but nothing happens on it: no population rounds, production, governance, unrest, hunger, technology, expenses or bankruptcy. It takes no standing orders. No spy can be sent to it.

**Trade:**

- It starts with 500 ducats. Once an hour, each at its own minute, it takes its open offers back, uses up what it has bought, and posts new ones.
- **It sells** what its land suits: goods that need no deposit, by the terrain, and those of deposits that everybody who sees the land can see. Each free province gives 10 units of each such good an hour, until the nation has 60. An occupied province gives nothing.
- **It buys** up to 15 tools and 15 pieces of clothing an hour, as far as its money goes.
- **Prices** are fixed for each good. There is no base price in the market, so they follow what the bots take goods to be worth.
- Its offers are open to every player nation that knew it when they were posted, and to no other minor nation. Transport, tariffs, embargoes and war count as for any nation.

**Favour:** each minor nation has a favour for each player nation, from 0 to 100. It changes once an hour, at the governance tick.

| What | Favour |
| --- | --- |
| Subsidy | 1 for each 50 ducats in the hour, at most 4 |
| Trade | 1 for each 100 ducats of goods that the two traded, at most 1 an hour; what is left over counts later, up to one more point |
| An hour in which it did not rise | -1 |
| Taking the first province from another minor nation | -20 with every other one |
| War between the two | It is 0 |

A **subsidy** is an amount of ducats per hour, up to 200, that a player sets with one command and ends with 0. It is paid every hour from what the treasury holds above 0. If that does not cover it in full, nothing is paid, the subsidy ends and the player is told. A war between the two ends it too. It is no treaty: ending it breaks nothing.

**Joining** is checked once an hour after the payments, one minor nation after the other in order of their IDs.

- It joins a nation whose favour has reached 100 and that is **fit**: still in the game, with a reputation of at least 40 and a relation with it that is not negative.
- Among those that are fit, the highest favour counts. If two have the same, it waits, so rivals can delay each other with subsidies. A nation that is not fit delays nobody.
- It joins nobody while it is in any war or one of its provinces is occupied.
- All its provinces [change hands](#changing-hands), and its money and goods go to the new owner. Its garrison goes home, its offers are cancelled and all subsidies to it end. Nobody loses reputation, and no relation with a third nation changes.
- For the diplomacy [score](#score) it counts for its new owner like an annexed nation, to the end of the match.

**Defence:** it starts with 2 units of the cheapest infantry of 1500 for each province, spread over its towns. They hold their place, fight what the rules of [combat](#combat) let them see, and never leave. While units are missing, a new one comes every 8 hours, in the town with the fewest, but not in one that is occupied or besieged.

**War:**

- It never declares war, joins no pact and is never called. An ally that does not know it is not called against it.
- Declaring war on it works as on any other nation. Whoever takes a province from it by occupation loses relation and reputation for a conquered minor nation, once for each minor nation.
- It accepts at once a proposal that holds peace and nothing else, and declines any other at once. In a [peace conference](#peace-conferences) it stays silent.

**End:** a minor nation without provinces is gone, with its offers, garrison, favour, subsidies and wars. Its ID stays. If it was conquered, the money and goods that it still had are lost to everybody.

Bots court minor nations near their land if they can afford it, trade with them like with anyone, and never attack them. The numbers are in `content/balance/diplomacy.yaml`, as `minor_*`.

### Vassals and annexation

A nation can put itself under another for protection, and later become a part of it. Both happen only by a treaty that both sign. Nothing can force either, also no [peace conference](#peace-conferences). Minor nations take no part in it.

#### Vassalage

- **The term** says which of the two becomes the vassal, and the tribute, from 0 to 30 percent. It has no end date. It can stand with other terms, such as a payment, or with peace in a war between the two, but not with a pact, whose place it takes.
- **Who:** a nation has at most one overlord. A vassal has no vassals, and an overlord has no overlord, but it can have several vassals. Both need land. An insolvent one can become a vassal, which with a payment in the same treaty is a way out of [insolvency](#solvency).
- **Tribute:** once an hour the vassal pays that share of the taxes that it really took in during the hour, rounded down, and at most what is in its treasury. What it cannot pay is not owed later, so tribute never makes a debt. The hour in which the vassalage begins counts in full.
- **Protection:** when somebody declares war on the vassal, its overlord is [called](#calls-to-arms), and the call always binds. An overlord that refuses or stays silent pays the usual price, and the vassal is free at once. The vassal is not called to the wars of its overlord. Nobody is called to a war that the vassal was in before, and an overlord with a truce with the attacker is not called, as with any partner.
- **Between the two** a declaration of war needs [notice](#notice), as with a pact. The notice breaks the vassalage.
- **What a vassal cannot do:** declare war on anybody but its overlord, or sign a defensive pact, an alliance or another vassalage. Those that it has end when it becomes a vassal, at no cost to anybody and without earning trust. All else stays its own: economy, trade, research, army, embassies, non-aggression pacts and peace.
- **Release:** the overlord can let the vassal go at any time, at no cost to either. The rest of the treaty goes on. The overlord still owes notice for 12 hours, so that it cannot release a vassal to strike it.
- **Breaking away:** the vassal can break the treaty like any other, at the price of a broken treaty. The overlord gets a cause for war, and the vassal owes notice for 12 hours.
- The vassalage also ends when one of the two is [eliminated](#elimination), and when the two are at war.
- **Public:** everybody knows who is whose vassal and since when, like the wars, so an attacker knows whom it provokes. Only the two know the tribute.

#### Annexation

- **The term** stands alone in its treaty. Either of the two can propose it, once the nation has been the vassal of that overlord for 72 hours without a break. The proposal and the acceptance are the consent, and there is no other way.
- **It is refused** as not possible if one of the two has no land, or if the vassal is at war, has an occupied province or owes a loan to a third nation, whose lender would lose it. All of this is checked with the proposal and again with the acceptance. A proposer is told only what it can know. If the reason lies hidden with the other nation, the proposal stays open and only the other nation is told that it cannot sign.
- **What happens,** all in one tick or not at all:
  1. The standing orders, market offers, open proposals and treaties of the vassal end, at no cost to its partners. What was set aside comes back. Loans that others owe it end too.
  2. All its provinces [change hands](#changing-hands). What is in the queues is cancelled with its usual refund.
  3. Its money and goods go to the overlord, and so does its debt, with the income and the credit that belong to it. Cargo that is under way to it goes on to the overlord. What the overlord has sold to it arrives at once.
  4. Its units, on land and at sea with all aboard, belong to the overlord. They stay where they are, without orders. Orders of others to attack them count against the overlord from then on, and those of the overlord itself end.
  5. Its spies end.
- **Technology** is not passed on.
- **Everybody is told** who was annexed by whom and when. The match keeps that with the time as a vassal, for the end of the match.
- The nation is [eliminated](#elimination) in the same tick.
- **The client asks** before a player becomes a vassal or gives up the nation, also when it is the player that proposes it. The safe answer has the focus. It warns an overlord that it takes over debts that it cannot see.

The numbers are in `content/balance/diplomacy.yaml`.

### Congress

Every 25 game years the nations vote on **one** resolution. It is a way to act together against a nation, or with one, without a war.

| Match | Proposals | Vote | Together |
| --- | --- | --- | --- |
| 7 days | 5.6 hours | 8.4 hours | 14 hours |
| 14 days | 11.2 hours | 16.8 hours | 28 hours |
| 30 days and infinite | 24 hours | 36 hours | 60 hours |

The first 10 of the 25 years are for proposals and the other 15 for the vote, so that players who are away for a night can still vote. A timed match has 11 votes, the last in 1775: the one that would end with the match does not take place. An infinite match goes on with them.

**Resolutions:**

| Kind | Effect if adopted |
| --- | --- |
| Embargo on a nation | No nation with a seat trades with it, and it with none, for 25 years |
| Claim to a province | For 25 years, the province costs the claimant a quarter of its points in a [peace conference](#peace-conferences), whoever holds it then. It does not change hands by itself |
| Condemnation of a nation | Its reputation falls by 20, once |

- **Who:** every nation with a seat that is still in the game can propose and vote, a vassal too, and as it likes. [Minor nations](#minor-nations) have no part: they do not vote, no resolution is about them, and an embargo does not bind them.
- **A proposal** is about another nation with a seat. Each nation has at most one, which it can replace or withdraw until the vote begins. Everybody sees all proposals and who made them.
- **A claim** is to a province that the nation owned at the start of the match or lost by an occupation, and that the nation of another player holds, as far as the claimant knows.
- **Which one comes to a vote:** that of the nation that has brought the fewest resolutions to a vote before, then of the one with the highest reputation, then of the one that comes first in the match. The others are dropped. Without a proposal there is no vote this time.
- **Votes:** a nation has as many votes as reputation at the moment of the result, and at least 10. It votes for or against, and can change that until the result. The proposer is always for, and the nation that it is about always against.
- **Silence** has a fixed meaning: the nation is for the resolution if its relation with the proposer is higher than that with the nation that it is about, and otherwise against. The game says beforehand which of the two it is.
- **Result:** it is adopted with more votes for than against. **A tie rejects it.** Everybody then sees how each nation voted, and with how many votes. Until then votes are secret.
- **When:** the vote is counted at the end of a tick, after the [eliminations](#elimination) of that tick. What was adopted takes effect at the start of the next, before any command.
- **At least 3 nations** with a seat must be in the game when the vote begins and when it is counted. Otherwise there is no vote, or it lapses.

**The embargo** works like one that each nation sets [itself](#market): it closes offers in both directions, and cargo on its way arrives. It breaks no treaty and costs nobody relation or reputation, because nobody chose it alone. What a nation has set itself stays as it is and counts again afterwards. Trade agreements go on, and count again too. It ends when the next Congress has voted, whatever that decides, so the same embargo can follow without a gap.

**If a nation loses the game,** its proposal and those about it are gone, and a vote on a resolution of it or about it lapses. An embargo on it ends, and so does its recognised claim. An embargo that it had proposed stays, since the others decided it too. Nothing is voted on after the end of the match.

**A win** is a resolution of one's own that was adopted. The game counts them for the [score](#score).

No standing order votes or proposes, since silence has a meaning of its own. Bots do both. The numbers are in `content/balance/diplomacy.yaml`, as `congress_*`.

### Loans and subsidies

- A **subsidy** gives an amount of money or of one good every N hours, K times.
- A **loan** lends money, which is paid with the signature and set aside with the proposal or acceptance like any payment. The borrower pays back a named total in K equal instalments, one every N hours. The last takes what rounding leaves. There is no other interest: the total says it. It is at least the sum lent and at most 200% of it.
- N is at most 168, K at most 48, and N times K at most 720 hours. A nation owes, or has asked to borrow, at most 5 loans. Only that nation is told when it is full.
- **When:** instalments are due on whole hours, counted from the first whole hour from the signature on. They are paid at the governance tick.
- **Nothing is set aside** for them, unlike for single payments. They are paid from what the payer has when they are due, and never on credit: an instalment that the free stock, or the treasury above 0, does not cover in full is late. It is tried again at each governance tick. A nation in debt has no money to give. Money that research, building or offers have taken before the hour is not there for an instalment.
- **Order:** of all instalments that are due, the one that became due first is paid first. Those of the same hour go by the order in which their treaties were proposed, and then of their terms.
- **A subsidy** that is late for 24 hours breaks the treaty, in the name of the payer, with all that a broken treaty means.
- **A loan** that is late for 24 hours is in **default**, which happens once to a loan and costs the borrower relation and reputation. All that is left is due at once, and each governance tick takes what the treasury holds above 0 until it is paid. The other terms of the treaty end at once, as when it is broken, but other loans in it go on.
- **No credit after a default:** until all of the loan in default is paid, the borrower cannot post an offer to buy, promise money in a treaty, at once or in instalments, lend or borrow. Its open offers to buy and its open proposals of that kind end, and the money that comes back is there for the lender. It can still sell, give goods, receive gifts, build, train and make peace. If a proposal asks a nation in default for money or offers it a loan, only that nation is told that it cannot accept.
- **Breaking** a treaty forgives what is left of the loans that the breaker lent. Those that the breaker borrowed are due at once: each governance tick takes what there is, and after 24 hours late they are in default too. An instalment that was late already keeps its time. A treaty of which only such a debt is left cannot be broken again, so no command frees a nation from a debt.
- **Trust:** a subsidy or loan of 24 hours or more that is paid to its end earns its payer trust, at most once in 24 hours, and not if the two nations had one the other way round at the same time. So paying each other in circles, or many small coins that come back, does not build a reputation. A treaty in which a loan was due at once earns nobody trust.
- **Elimination:** the treaties of a nation that is [eliminated](#elimination) end without blame, and so do the proposals to and from it. What was set aside goes back, and its loans are forgiven, both those it owes and those it lent. A [liquidation](#liquidation) that pays the debt ends no treaty.

The limits are in `content/balance/diplomacy.yaml`.

## Military

| Class | 1500 | Later | Strong against | Weak against |
| --- | --- | --- | --- | --- |
| Infantry | Pikemen, swordsmen | Musketeers, line infantry | Cavalry | Artillery |
| Ranged | Archers, crossbowmen | Arquebusiers, skirmishers | Infantry | Cavalry |
| Cavalry | Lancers, light horse | Dragoons, hussars | Ranged, artillery | Infantry |
| Artillery | Catapults | Bombards, field guns | Forts, infantry | Cavalry |
| Navy | Galleys, junks, carracks | Galleons, frigates, ships of the line | Trade, transports | Coastal forts |
| Transport | Merchant ships | Merchant ships | None | Navy |

The units and their numbers are in `content/units/`, and the matchups in `content/balance/military.yaml`.

- **Real-time control** as in classic RTS games: box select, move, attack, patrol, guard, stances, control groups.
- **Supply:** units draw food and gunpowder within supply range. Beyond it they lose morale, then strength. See [Supply](#supply).
- **Combat** resolves every 5 ticks from strength, class matchup, terrain, morale, supply and general. See [Combat](#combat).
- **Morale:** a unit at 0 routs to the nearest safe town. See [Rout and rally](#rout-and-rally).
- **Sieges are slow on purpose:** at least 2 hours for a town, 6 for a fortified town and 12 for a capital. A sleeping player can lose a border town but not a nation. See [Sieges](#sieges).
- **Occupation is not ownership.** A province changes owner after 48 hours of occupation, or later in a peace conference. See [Occupation](#occupation).

### Movement

A player orders one or more units to a hex, or gives them one of the other [orders](#orders-and-stances).

- **Speed:** a unit with speed 1000 in `content/units` enters a hex of cost 100 in one minute. Costs per terrain are in `content/balance/movement.yaml`: plains are 100, forests 150, hills 200, mountains 300. A step takes the unit's speed and the cost of the hex it enters, rounded up to whole ticks.
- **Land and sea:** land units move on land and ships on water. A land unit crosses water [aboard a ship](#navy).
- **The way** is the cheapest one over the map as the nation knows it. Unexplored hexes count as open, at a cost of their own. A unit that finds the next hex closed plans again with what it now sees, and stops if there is no way left.
- **Orders:** an order names at most 400 units. It takes all of them or none: one unit that is gone or not the player's refuses the whole order. It is also refused if, as far as the nation knows, none of the units could ever enter the hex. A unit that finds no way stays where it is.
- **A new order** replaces the old one. If the next hex stays the same, the unit keeps the part of the step that it has done. **Stop** gives up the step at once.
- **Planning takes turns:** each nation plans its ways in the order of its orders, a limited amount each tick. So hundreds of long ways at once start over a few seconds, not all in the same tick.
- Units pass through each other. An enemy strikes them on the way but does not stop them, and borders do not either.
- **Stacking:** at most 10 land units and 6 ships of one nation *stand* on a hex. Only the player's own units count, with those on their way to stand there, so the limit says nothing about others. Units pass through full hexes freely. A group that is ordered to one hex fills it and then the nearest free hexes, each next to one before it, over what the units can enter as far as the nation knows. A unit that arrives on a hex that has filled up goes on to the nearest free one. New recruits and units that are already there may exceed the limit and are not moved. A unit that is told to stop on a full hex stays.
- **Formations:** in a *loose* group each unit has its own way and speed. In one that goes *together*, all have the speed of the slowest, so they arrive close together if they start together. If a group needs several hexes, those furthest from where it comes from are the front. Infantry stands there, then come cavalry, ranged units and artillery.

### Orders and stances

| Order | What the units do |
| --- | --- |
| Move | Go to the hex and ignore everybody |
| Attack-move | Go to the hex. Go after hostile units that come near, and then go on |
| Attack | Go after one foreign unit that the player sees |
| Patrol | Go from where they are along up to 8 waypoints and back, again and again. Go after hostile units like on an attack-move, but not far |
| Guard | Stay within 2 hexes of another own unit, or on a hex. The stance says what they do about hostile units |
| Stop | Stay, without an order |
| Embark | Land units walk to a ship of their nation and go aboard, see [Navy](#navy) |
| Disembark | Ships sail to a hex of land and put who is aboard ashore there |

- **Going after a unit** means going to its hex, or the nearest free one, for as long as the nation sees it. The way is planned again when the target has moved, for a far target only after it has moved an eighth of the distance. Only a unit of a nation at [war](#war-and-peace) with the player can be gone after, and the order ends with the war.
- **Lost targets:** if the target of an attack goes out of sight, dies or changes its owner, the units go to the hex where the nation last saw it, and the order ends there. The player is not told which of these it was. A unit that comes back into sight is a new unit to the player and to the order, so nobody goes after it again.
- **Engaging:** a unit on an attack-move or a patrol goes after a hostile unit within 3 hexes, if it can go there in a straight line. That keeps units from walking round a bay to an enemy on the other bank. It gives up when the enemy is lost, or is more than 6 hexes away: from the unit on an attack-move, and from where it left its way on a patrol. A patrol goes back to that place first. Merchant ships and civilians never engage by themselves.
- **Stances** belong to the unit and stay until they are changed. They count while a unit has no order or guards something:

| Stance | Engages |
| --- | --- |
| Hold | Nobody. The unit never leaves its hex by itself |
| Defensive, that of a new unit | What is next to it and to the place where it stands, or near the unit that it guards |
| Aggressive | What is within 3 hexes, up to 6 from the place or the unit that it guards |

- After that, the unit goes back to where it stood or to what it guards. A guard of a unit has no order left when that unit is gone.
- **Who is hostile** is one question that movement asks: is this nation hostile to that one? It is if the two are at [war](#war-and-peace). An order to attack names a unit that the player sees of such a nation.
- **Limits:** a nation looks for hostile units near its own once a second. All ways, also those after an enemy, share the planning of the nation, and its earlier orders come first.
- The numbers are in `content/balance/movement.yaml`. Falling back at 40% strength is a [standing order](#offline-play-standing-orders), not a stance. A standing order can also set the stance of units, and then it overrides what the player sets by hand.

### Combat

- **Forts** strike too, see [Sieges](#sieges).
- **Who fights:** units of hostile nations, on the same hex or next to each other, if the striker's nation sees the target. Hostility is the question in [Orders and stances](#orders-and-stances), so nobody is harmed without war.
- **Land and sea:** land units and ships harm each other only where there is a matchup for it. There is none yet, so they do not. Fort fire on ships is a part of sieges. Merchant ships and civilians never strike, and civilians are not harmed.
- **Rounds:** every 5 ticks, which is a second, each unit strikes one target. All losses are worked out from the state before the round and then taken at once, so no order of units or nations matters, and two units can bring each other down.
- **Target:** the unit that the striker goes after, by an order or by itself, if it is in reach. Otherwise the one with the best matchup, then with the fewest quarters of its strength left, then the nearest, the one furthest north and west, and the one seen first. The player can see all of that.
- **Units on a simple move** and [routed](#rout-and-rally) units do not strike, but can be hit. All others strike what is in reach. *Hold* does so without leaving the hex.
- **Damage** is a share of the striker's full strength, times the matchup, the cover of the target, the [supply](#supply) of the striker and luck of up to 30% either way. A unit with nearly no strength left still deals half, and one with nearly no morale does too; one with neither deals a quarter.
- **Terrain** covers a unit that stands and goes after nobody: hills, for example, take away a quarter of the damage. One on the way or after an enemy gets nothing.
- **Losses:** a unit that is hit loses strength, and morale at one and a half times that share. So morale is gone after two thirds of the strength, and the unit [routs](#rout-and-rally). Only ships get strength back, [in port](#navy). A unit without strength is gone, and its people with it.
- **Strength** is that in `content/units`, with what the technologies of the nation add when the unit is made. A technology learned later does not change units that exist.
- **Pace:** of two fresh units in an even fight on open land, one routs after a little under 3 minutes. With a good matchup it takes about 1½ minutes, and ten units rout one in about 12 seconds.
- There are no generals yet.

The numbers are in `content/balance/military.yaml`.

### Recruitment

- Each province has one queue, beside that for buildings, with at most 8 units. It is worked on from the front, one unit at a time. It can be reordered like the queue for buildings.
- When a unit reaches the front, its whole cost is set aside and its people leave their work. If the nation lacks any of the goods or money, or the province the people, the queue waits and nothing is taken. Buildings, training of workers and upkeep come first in each economy tick.
- Only laborers join, and at least 1 unit of population stays in the province. Recruits are not in the population: they do not work, eat or pay taxes.
- Cancelling sends all the people home. It gives back the part of the cost for the training that is not done, rounded down.
- If a province changes owner, its queue is cancelled. The nation that paid gets the refund, and the people stay in the province.
- Work on recruitment rests while a nation is insolvent. A unit that needs a technology cannot be ordered without it.
- A technology changes the cost and time of units whose training starts after it is learned. Recruits in training keep the cost and time that they began with.
- A new unit appears in the town of its province. Ships can be recruited in every province on a coast, without a port, and appear on the sea hex at that coast that is nearest to the town.
- The page of a province shows the queue, what each unit takes and why it waits. In an [occupied](#occupation) province that is the occupation.
- A nation can **disband** a unit at any time. Its people become laborers of the province where it stands, if the nation owns that, and otherwise of its own province with the nearest town. Occupied provinces take them only if the nation has no other. The goods and money are lost. A nation without a province cannot disband.

### Upkeep and morale

- A unit costs money every economy tick, from the one after it was finished. This is part of the upkeep of the nation, so it can lead into debt. What units eat and use is a matter of [supply](#supply).
- Morale goes from 0 to 1,000, and a new unit has all of it. It falls by 1 per economy tick while the nation is insolvent. So an army that is never paid has none left after 16 hours and 40 minutes, before the nation is bankrupt, and then it routs.
- Otherwise morale comes back, unless the unit is short of [supply](#supply), and not in the economy tick after a unit was hit, so not for 1 to 2 minutes. In a province of its nation or of an ally that is not [occupied](#occupation) as far as the nation knows, and for ships next to the coast of one, it rises by 100 per economy tick: 10 minutes from none to all. Elsewhere it rises by 34, a third as fast. Strength does not come back with it: see [Navy](#navy) for ships.

### Supply

- **Sources:** the towns of the nation's own provinces that are [connected](#transport) to its capital, and the capital itself. A nation without its capital draws from the province that its trade goes from. Ships draw from the sea hexes next to each such province that has a port which is not blockaded. An [occupied](#occupation) province is no source for its owner. Land units also draw from the town that their nation occupies. The provinces that the nation last saw an ally hold count too, with all their coasts, whether or not they have a port.
- **Range:** the cost of the way from the nearest source, over the map as the nation knows it: 12 hexes of plains on land, fewer through hills or jungle, and about 40 hexes at sea. Unexplored hexes count at their guessed cost, as for [movement](#movement). In every own connected province a land unit is in range. Only what the nation has and knows decides this: no foreign unit cuts supply yet.
- **Consumption:** every economy tick, each military unit and merchant ship that is in range draws its food and supplies from the national stockpile. The people eat first, and any food feeds soldiers as it feeds people. If the stock does not cover all that they need, every one of them gets the same share, so all of them have less than they need. Nothing is on credit.
- **Stages:** a military unit counts the economy ticks in which it has had less food than it needs, whether it was out of range or the stock was empty.

| Stage | Ticks of shortage | Morale | Strength | Deals in combat |
| --- | --- | --- | --- | --- |
| Supplied | 0 | Comes back | No change | 100% |
| On rations | 1 to 10 | Does not come back | No change | 100% |
| Short | 11 to 60 | Falls by 10 a tick | No change | 75% |
| Starving | 61 or more | Falls by 10 a tick | Falls by 1% of full strength a tick | 50% |

- **Losses** happen only in a tick in which the unit goes without. A unit that is fed again counts down, 5 ticks for each one with enough, from at most 61. So it is short for 10 minutes and on rations for 2 more, loses nothing in that time, and then its morale comes back. Lost strength does not.
- **A unit without strength** is gone, and its people with it, like one that fell in battle.
- **Gunpowder** and other supplies besides food do not starve a unit. While a unit is in range and the stock does not cover all units that use the good, it deals 50%. Out of range it stays as it was when it last drew. Of this and the stage, the lower number counts.
- **Merchant ships** eat, but nothing happens to them if they get nothing. Civilians eat only if the content says what, and nothing happens to them either.
- **A cut-off army** that never gets back: from full morale and strength it routs after 110 minutes with half its strength, flees to a town, and is gone after 160 minutes unless the way takes it into range in time. If it gets there, it is fed, rallies once its morale is back, and keeps the strength that it had left. A routed unit whose town is out of range, or whose nation has no food, cannot rally, and starves there.
- **What the owner sees:** the stage of each unit, whether it goes without gunpowder or another such good, and on the map where supply reaches.
- **What others see:** only the owner learns any of this.

The numbers are in `content/balance/military.yaml`.

### Rout and rally

- A military unit whose morale reaches 0 **routs**, whether from battle, from going unpaid or for want of supply. It drops its order and flees. It does not strike and does not go after anybody, but it can be hit. Merchant ships and civilians do not rout, and a unit aboard does only once it is on land. A routed ship flees with who is aboard.
- **No orders:** an order to move, stop, attack, patrol or guard leaves routed units out. If it names no others, it is refused like an order that none of the units can carry out. The stance can still be set, and the unit can be disbanded.
- **Which town:** one of its own nation that is not [occupied](#occupation), one that its nation occupies (by land only), or one of an ally, nearest by the cost of the way over the map as the nation knows it. Of several equally near it is the one furthest north, then west. An ally's town counts if the nation last saw it in the ally's hands. A town is **safe** if no hostile unit that the nation sees is on it or next to it. Ships flee to the sea hex where new ships of a coastal province appear.
- **The way** avoids all hexes on or next to hostile units that the nation sees, except the one where the unit starts. If no safe town has such a way, the unit takes the nearest safe town that it can reach at all. If there is none, it stands where it is, still routed. A full town is treated as in [Movement](#movement): the unit stops on the nearest free hex, or in the town if that hex is in danger.
- **Looking again:** it looks for another way when a hostile unit comes to its town or into its way, and else every 30 seconds while it is not there yet or has found no town. A hostile unit that its nation does not see changes nothing.
- **Rallying:** a routed unit obeys again once it has 300 morale and is in the town that it fled to, or has found none. It never rallies on the way. At home that takes about 3 minutes.

### Navy

Ships move on water like land units on land, and never leave it. No order, chase, rout or new recruit puts a ship on land or a land unit on water. A land unit is on water only aboard a ship.

**Fleets** fight by the rules of [combat](#combat), with the matchups of `content/balance/military.yaml`. Of two equal fleets of galleys or frigates, one routs after a little under 3 minutes. Galleons and ships of the line beat galleys several times as fast. Merchant ships do not strike.

**Transport.** Each type of ship carries the number of land units that `carries` in `content/units` says: merchant ships 5, junks, carracks, galleons and ships of the line 2, galleys and frigates none. Any land unit can go aboard, civilians too.

- **Embark** names land units and one ship, all of one nation. Each unit walks to a hex of land next to the ship, the one nearest to it that it can enter, and is aboard after 30 seconds there. It follows a ship that moves along the same coast. The order ends if the ship is gone or full, or has no land next to it that the unit can reach. It is refused if the ship carries nobody or is full, or if none of the units is next to it or could walk to the coast there when the order is given. Ships and units that are aboard are left out.
- **Disembark** names ships and a hex of land. The ships with units aboard sail to the nearest water next to that hex, and 60 seconds after one has arrived, its units go ashore: on the hex, and if that has its limit of units, on the nearest free hexes of the same land. Those for whom there is no room stay aboard, and the order ends. It is refused if none of the ships has anybody aboard, or if the nation knows that the hex is water or that no ship can lie next to it. Units may land on any coast.
- A new order replaces these like any other. An embarking unit takes no place in the [stacking](#movement) limit, and ships above the limit still go to the coast that they were sent to.

**Aboard**, a unit is where its ship is, and not on the map for anybody else. It takes no place on a hex, sees nothing, does not strike, cannot be hit, chased or guarded, and takes no order. Move, stop, stance and the other orders leave it out; its ship is ordered to disembark it. It cannot be disbanded, and nor can a ship with units aboard. It costs upkeep and draws [supply](#supply) by sea where its ship is. Its morale changes as that of a ship, and if it is gone, it routs when it lands. A ship with units aboard carries no [goods](#transport).

**Sinking:** a ship that is gone, in battle or by starving, takes all who are aboard with it, and their people.

**Repair:** a ship that has no order, was not hit a short while ago and lies on water next to a province of its nation with a [connected](#transport) port that is not blockaded, or next to a coast that it last saw an ally hold, gets 1% of its full strength back every economy tick. All of its strength costs half the money price of the ship, in proportion to what comes back. Nothing is on credit: a nation that is insolvent repairs nothing, and one with too little money for all of its ships repairs each by the same share. Ships that are short of supply are repaired too. Land units do not get strength back.

### Blockade

No command starts or ends a blockade. A fleet blockades by presence, as an army [besieges](#sieges).

**Command of the water** decides who blockades and who [raids](#raiding). A nation has it around a sea hex if its warships there are stronger than all that are hostile to it there together.

- What counts are warships on the hex or next to it that are not routed, also those with units aboard. Merchant ships do not count. Strength is counted in quarters, so a fresh ship of any type counts 4.
- It takes more than the enemies have: with equal fleets nobody has command. Nations that are not at [war](#war-and-peace) with each other each count alone, allies too, and do not take it from each other. So several nations can have command of the same water.
- It is decided once a second, after [combat](#combat). It does not matter who sees whom.

**A blockade** is laid by a nation at war with the owner of a province that has had command of the water at its harbour for 60 seconds without a break. The harbour is the sea hex where new [ships](#recruitment) of the province appear, so every coastal province has one, with or without a port.

- **It ends** within a second when command is lost, for example because the fleet leaves, is beaten or meets a relief as strong as itself, and at once with peace, when the province changes its owner, or when either nation is annexed or out of the game. The next one takes the 60 seconds again. That goes for the heir of an annexed nation too.
- **Several nations** can blockade a harbour at the same time, each with its own 60 seconds. The port is open once the last of them is gone.
- **Sieges** are a matter of land units, and a blockade is no part of one. Who [occupies](#occupation) the town does not blockade it. An occupation by another nation changes nothing about a blockade, but an occupied port is closed to its owner anyway.
- **What it does:** while a port is blockaded,
  - no goods go [through it](#transport), in neither direction. A province without another way is cut off, its extraction and workshops stop, and nothing is lost;
  - it is no source of [supply](#supply) for ships, and a province that is cut off is none for land units;
  - no ship is [repaired](#navy) by it;
  - the [distance](#governance-the-brake-on-fast-expansion) of a province that is cut off is measured in a straight line, so its load rises.
- **What it does not do:** it does not close the [market](#market). Offers match and cargo leaves as before, because trade goes from capital to capital and not through a certain port. Only raiding harms it. Ships can still be recruited, and they can sail out and in.
- A blockade of a harbour without a port does nothing. If a port is finished there, it is closed from the start.

The time is `blockade_ticks` in `content/balance/military.yaml`.

### Raiding

A fleet captures the cargo of the [market](#market) that comes near it. This needs no command either.

- **Where cargo is** follows from its way and the time since it left. That is the quickest way between the two capitals, which nobody is shown.
- **Who captures it:** a nation at war with the **buyer** that has [command of the water](#blockade) around the hex of the cargo. This is looked at once a second. Of several such nations the strongest there takes it, and of equal ones the one that comes first in the match.
- **Whose cargo:** the goods belong to the buyer from the match on. So goods that an enemy has sold to a neutral nation are safe, also those from a blockaded port, and goods that a neutral nation has sold to an enemy are not.
- **On land** cargo is safe.
- **Escort:** warships of the buyer near the cargo, or of anybody else at war with the raider, count against its command. If they are at least as strong, it takes nothing.
- **The goods** all go to the raider at once, into its national stock, wherever that is and also without a capital. Nothing is created or lost.
- **The money** does not move: the seller keeps the payment, the treasury of the buyer keeps the tariff, and the buyer bears the loss.
- Subsidies, loans, tribute and other payments of treaties do not travel, so nobody can raid them. Neither can the goods within a nation, which only a blockade stops.
- **What is told:** the buyer learns that cargo was captured, which goods and how much, and by whom if it sees a warship of the raider that was near enough. The raider learns what it got, but not whose it was. The seller learns nothing. The market panel lists the latest 20 raids of a nation (`raid_reports` in `content/balance/economy.yaml`).

## Technology and espionage

About 60 technologies in five branches: agriculture, industry, seafaring, warfare, statecraft. Each has a historical year before which nobody can unlock it. They are in `content/techs`.

A technology unlocks a unit or a building, or changes one number of the nation by a percentage: an output, a stat of a unit class, or a balance number such as tax or transport. Without any technology a nation can make everything except porcelain, gunpowder and cannon, and has a unit in every class.

| Route | How it works |
| --- | --- |
| Research | Spend money and paper; cost follows calendar pace |
| Diffusion | Each partner or neighbour who knows it lowers the cost by 10%, up to 50% |
| Treaty | Trade it as a treaty term |
| Espionage | A spy steals progress, at risk of capture |

- **Knowledge:** a nation starts with its common, regional and head start technologies, and never loses one. Nobody learns a technology before its year, by any route.
- **Effects** count at once, for the whole nation. If several technologies change the same number, their percentages are added. The result is rounded down. A building or unit that already exists or is ordered stays, even if its nation lacks the technology for it.
- **Queue:** a nation queues up to 8 technologies and can reorder and cancel them. Work goes to the first one that can proceed: its year has come and the nation knows its prerequisites. The others wait, and the player sees why. A technology can be queued long before its year, but work on it does not begin earlier. The work that is done stays with a technology that is moved, or cancelled and queued again.
- **Time:** 6 game years of work for any technology, so 3.4, 6.7 or 14.4 hours in a match of 7, 14 or 30 days.
- **Price:** in proportion to the value of the technology and the length of a game year, so that it is the same share of what a nation earns in every match. It is paid bit by bit, every minute of work, and the parts add up to exactly the price. A technology of 100 points costs 336, 672 or 1,440 ducats and 56, 112 or 240 paper; one of 30 points 100.8, 201.6 or 432 ducats and 16.8, 33.6 or 72 paper.
- **No credit:** research comes after upkeep, all orders of the player and treaties, and spends only what the nation has. If it lacks money or paper for the next minute of work, or is insolvent, research waits and takes nothing. It does not go on to the next technology instead.
- **Discount:** a neighbour owns a land province next to one of the nation, and a partner has a treaty in force with it. A nation that is both counts once. The discount applies to the work done while it holds. The player sees the percentage, but not who causes it.

The numbers are in `content/balance/technology.yaml`.

**Every nation has one head start** that no other nation knows at the beginning, and all starting packages have equal value. Ming China has gunpowder, Venice double-entry banking and Portugal the ocean-going caravel. Everyone else must research, trade for or steal these. The full list is in [world-and-history.md](world-and-history.md#starting-technology).

### Spies

Spies are people of a nation, not units on the map. A nation has a list of up to 4. Each costs 200 ducats and starts with skill 1. A spy is idle, on a mission abroad, or on duty at home as a counter-spy. All spending is from what the nation has: nothing is on credit, and an insolvent nation can neither recruit nor send a spy abroad.

| Mission | Price | Length | Success | Capture, at least | Effect of success |
| --- | --- | --- | --- | --- | --- |
| Scout | 50 ducats | 30 min | 60% | 10% | The nation sees one foreign land province, which it must have explored, for 60 minutes |
| Steal technology | 150 ducats | 2 h | 35% | 25% | 30% of the work on one technology is done |
| Sabotage | 100 ducats | 1 h | 45% | 20% | One building in a foreign province, which the nation must have explored, rests for 60 minutes |
| Counter-spy | Free | No end | None | None | Spies of others are caught more often |

- **Skill:** each success of a mission abroad adds one level, up to 5. Each level above the first adds 8 percentage points to the chance of success, which is at most 95%.
- **Success and capture** are two separate draws at the end of the mission. A spy can do its work and be caught after that.
- **Shown chance:** the player sees exactly the chance of success that is used, because it depends only on the mission and the skill. Counter-spies of the target never change it.
- **Counter-spies** raise only the chance of capture, by 10 percentage points for each level of each counter-spy, up to 90%. The player sees the chance without them, as the least that it can be.
- **Theft:** the player names the nation and the technology. The year of the technology must have come, and the thief must lack it and know its prerequisites. If the target does not know it, the spy finds nothing and says just that. The nation learns the technology once the work on it is complete, as with research.
- **Sabotage:** the server chooses among the buildings that make something, roads and ports. The player learns only that it worked, or that there was nothing to sabotage. The owner sees which building rests, but not who did it or for how long.
- **Target of scouting and sabotage:** the nation that owned the province when the player last saw it. If it has changed hands since, sabotage finds nothing.
- **Capture:** the spy is lost, and the relation of the two nations falls. The victim learns who sent the spy and on which mission, but not its aim. If a spy is not caught, the victim is told nothing.
- **Recalling** a spy ends its mission without a refund. A spy can be dismissed at any time.
- **Reports:** a nation keeps the latest 20.

The numbers are first estimates, in `content/balance/espionage.yaml`. Inciting [unrest](#governance-the-brake-on-fast-expansion) is a mission for later.

## Offline play: standing orders

Standing orders are part of the simulation and run identically whether or not the player is connected. Other players cannot see whether someone is online.

| Order | Example |
| --- | --- |
| Trade | Buy up to 200 grain at 5 ducats or less while stock is under 500 |
| Build queue | Ordered list per province; waits for resources |
| Reserves | Never let grain fall under 300 or treasury under 1,000 |
| Train workers | Keep at least 5 artisans in a province |
| Recruitment | Keep 6 infantry in each border town |
| Military stance | Hold in this province, be aggressive everywhere else |
| Fallback | At 40% strength, retreat to the nearest owned or allied town with a safe path; if none exists, hold |
| Diplomacy | Auto-accept trade agreements above relation 50; always join defensive wars |
| Alerts | Email or browser notification for war, siege, insolvency, or a proposal or question |

Rules run in player-set priority. Reserves always win over spending. A run that could not complete appears in the ["while you were away" report](#while-you-were-away) with its reason.

So far a nation can set reserves, and train workers, trade, build, recruit, set stances, fall back, and answer proposals and calls to arms by rule. [Alerts](#alerts) are no rule of a nation: each player chooses them once for all matches. No rule exists until a player puts it, so a new player has none.

### While you were away

Whoever comes back to a match that went on for at least 10 minutes without them gets a report. After a shorter time, or if the match was paused, there is none.

- **What it tells:** what changed for the nation since the last visit, at most 7 days back, and nothing that the player could not have seen by watching. What is told in one visit is not told again in the next. What still goes on, such as a siege or a blockade, is, for the new time only.
- **Importance:** every kind of event has one of four levels.

| Level | Events |
| --- | --- |
| Critical | War declared or noticed, a war joined, a call to arms that waits or was missed, a town or province lost, the capital besieged, insolvency and bankruptcy, goods sold to avert a bankruptcy, a peace conference on the nation, its demands and its result, the nation becoming a vassal or annexed, a loan in default, a vote of a [Congress](#congress) on the nation, or a resolution adopted against it |
| Important | A town besieged, taken, freed or left, a port blockaded, cargo captured by an enemy, a province or minor nation gained, a minor nation lost to another, peace, treaties signed, broken or ended, proposals that wait or were missed, declined, lapsed or closed, a [historical event](#historical-events) that asks the nation, and what was decided, other peace conferences, a vassal or overlord lost or a vassal gained, a nation annexed, a nation that lost the game, units lost, hunger, high unrest, a subsidy that stopped, a rule that failed, a vote of a Congress that waits or was missed, and other results of one |
| Normal | A historical event that asked the nation nothing, an annexation by others, the end of an embargo of a Congress on the nation, a technology learned, a find of a survey, a spy caught or lost, a mission done, units attacked, cargo captured from an enemy |
| Minor | Buildings finished, units recruited, goods bought and sold, workers trained, what the rules did |

- **At most 12 lines**, however much happened. Similar events share one: "3 provinces lost: Kent, Essex, York". The more important come first, then what still goes on, then what happened to more places or nations, then the newest. At most 4 lines are about rules. The rest is counted by kind.
- **Rules:** one that failed is told with what stopped it, for how long, and whether it still does. What a rule did is summed up for each rule. A treaty that a rule signed or a war that it joined names the rule.

Not told are chat, which has its own history, the blockades that the nation itself lays, and the end of a [move of the capital](#moving-the-capital). If a proposal of only gifts or payments at once is gone, the view does not say how, so the report says only that it is closed.

- **Reserves:** for money and for each good a nation can set an amount that its standing orders must leave in the national stock. They bind every rule, whatever its priority, and nothing else: not what the player orders itself, and not food, upkeep, debts or treaty payments, which must be paid. Money means what lies in the treasury, which is empty while there is a debt. Player agents will be held to the reserves too (P12).
- **Rules:** each nation has one list, and its order is the priority. A rule has a number that is never used again, a kind with its parameters, and is on or off. A nation can have at most 50 (`content/balance/orders.yaml`).
- **When:** rules run directly after the commands of a tick, before movement. Those about the economy, recruits, stances and answers run once in each economy tick, and those about falling back once a second, with each round of combat. They run nation by nation and by priority, and each sees what those before it did. They run the same whether or not anybody is connected.
- **Cost:** a rule says what it would do and everything that it costs, and acts only if the whole cost is above the reserves. What was ordered and is not yet paid counts as spent: workers who wait for their training, a building that a rule ordered and that is next in its queue, and all recruits that rules ordered. A rule can do no more than a command of the player.
- **Paid later:** what a rule ordered is paid only while the reserves stay, also when they were set or raised afterwards. Until then it waits. What the player orders itself replaces the order of the rule and is not bound.
- **Train workers:** "keep at least N artisans (or masters) in this province", with N from 1 to 1000. It orders what is missing, counts those who wait for their training, and orders fewer if the people or the stock above the reserves allow only some.
- **Buy:** "buy up to N of a good at P or less each, while the stock is under S". When the stock and all cargo of the good on its way are under S, the rule posts an offer to everyone for what is missing, rounded up to whole units: at most N, and fewer if the money above the reserve pays only for some. **Sell:** "sell up to N at P or more each, while the stock is over S". It offers what is above S and the reserve of the good, and at most N.
- **Offers of rules** follow the rules of the [market](#market), with its limits on quantity, price and open offers.
  - A rule has at most one open offer. It rests in the market until it trades, and what is left of it after a trade stays. The next one follows in the first run after it is gone, also if the player cancelled it by hand. To stop that, turn the rule off.
  - What an offer sets aside is spent. It counts neither as stock nor against a reserve that is raised later. The one exception is the rule that sells: it takes its offer back once the stock and the offer together are not above S and the reserve.
  - When the stock no longer asks for the offer, the rule cancels it in its next run and gets everything back. Then it posts nothing for 10 minutes (`content/balance/orders.yaml`), so a stock that moves around S does not make it post and cancel in turns.
  - The next run also cancels the offer of a rule that was changed or turned off. Removing a rule cancels it at once.
  - Two rules of a nation never trade with each other, and each counts only its own offer. A nation that may not buy, because of a debt or a loan in default, gets that as the outcome.
- **Build:** an ordered list of up to 10 entries for one province, each "this building, until the province has N of them". When the construction queue of the province is empty, the rule orders the first entry that is not reached. It waits for the money and goods of that entry and does not go on to the next. It passes over an entry that the province cannot have now, for want of a place, a known deposit, a free slot or a technology, and comes back to it when that changes. It remembers no position, so it builds again what was lost and counts what the player built. What it has ordered stays in the queue when the rule is turned off or removed, and can be cancelled there.
- **Recruit:** "keep at least N units of this type in this province", or "in each border province", with N from 1 to 100.
  - It counts the nation's units of the type that stand in the province, are aboard a ship at its coast or, for ships, lie next to its coast, and those in its recruitment queue. A ship next to two provinces counts in both. The rule orders what is missing, and fewer if the people, the queue or the stock above the reserves allow only some.
  - A **border province** is one of the nation's own that touches by land a province that the nation last saw another nation hold, as owner or occupier, which is not its ally. Land that nobody owns makes no border. The rule goes through them in the order of their IDs. For ships it leaves out those without a coast.
  - **Units that march away are missing, and the rule replaces them.** A player who keeps sending the garrison to the front gets a new one each time, as long as there are people and stock. The reserves are the limit.
  - It recruits nothing while the nation is insolvent, or in a province that is hungry or occupied. What it has ordered stays in the queue when the rule is turned off or removed, and can be cancelled there.
- **Units of a rule:** a rule about stances or falling back is for all land units, all warships, or all military units that are in one province at that time, which may be anybody's or a sea zone. Of the rules of one kind that are on, the first by priority that has a unit among its units decides about that unit. So "never fall back" for one province above "at 40%" for all land units keeps a garrison there. Merchant ships and civilians are never among them, and neither are units aboard.
- **Stance:** "these units have this stance". In each economy tick the rule sets it for those that have another one. While it is on, it overrides within a minute what the player sets by hand.
- **Fall back:** "these units withdraw when their strength is P% of full or less", with P from 0 to 90, where 0 means never.
  - An army is all units of the nation on one hex that the same rule decides about. It falls back if one of the units on the hex was hit since the last economy tick and the strength of the army together is at P or under it.
  - It goes where units that [rout](#rout-and-rally) would flee: to the nearest safe town that is its own, occupied by it or an ally's, by a way that avoids the hostile units that the nation sees, or by the shortest way if there is none that does. Warships go to the harbour of such a town. If the town is full, some units stop next to it.
  - If there is no such town, the army holds, and the outcome says so. The rule looks again every 30 seconds.
  - An army that is in or next to a safe town stays. A town with an enemy next to it is not safe, so its garrison leaves too, unless a rule above says otherwise.
  - Units get a plain order to move. So the player can call them back with another one, and units that are on such an order, embark or disembark are left alone, whoever gave it. All others fall back, also those that guard, patrol or attack. Units that rout already flee and are left out.
  - The way counts against the planning of the nation. The orders of the player come first, so the army may leave a little later.
  - The enemy can still strike units on their way out, and one that is weak may not make it.
- **Answer proposals:** "proposals from this nation, or from anybody, with these kinds of terms, when our relation is at least R: accept them", or "at most R: decline them, or leave them for me", with R from -200 to 200. The kinds of terms are any of embassy, trade agreement, non-aggression pact, defensive pact, alliance and peace.
  - **Accept** needs every term to be of a chosen kind, or a payment, subsidy or technology that the other side gives for nothing. So a gift is accepted with whatever kinds are chosen, also with none. A proposal by which the nation would give or owe anything is never accepted by a rule. That means a payment, subsidy or technology from it, a loan in either direction, any embargo, and any [vassalage or annexation](#vassals-and-annexation), also one by which the nation would gain. So a rule never costs goods or money, and no reserve is asked.
  - **Decline** needs only one term of a chosen kind, whatever else is in the proposal. With no kind chosen it is about every proposal of the nation and the relation.
  - **Leave** is like decline, but does nothing, and no later rule touches that proposal.
  - A proposal that cannot be signed now, for example because the two have an embassy already, is left for the player, and later rules do not touch it either. The outcome says "not possible", and no more than the player would learn by accepting. The rule tries again each minute. That changes nothing and costs no more than to look whether it would work.
  - An answer with other terms is a proposal like any other. A rule never proposes anything, and never answers with other terms.
- **Answer calls:** "calls from this nation, or from anybody, in every war or only in wars in which the caller was attacked, when our relation is at least R: join", or "at most R: refuse, or leave them for me". The caller was attacked if the enemy declared their war, which is public. A caller that has itself joined a war is the attacker. Joining and refusing do what the [command](#calls-to-arms) does, with a notice if there is a pact with the enemy.
- **Order of answers:** for each proposal and each call, the first rule about it that is on decides. A rule answers all that it is about in one run: what lapses first comes first, then by nation and number, or by caller and enemy. Each answer sees what those before it changed, also the relation. What no rule is about waits for the player and lapses as usual, so silence on a call is still a refusal. A bankrupt nation answers nothing, and the outcome is "insolvent".
- **What these rules risk:** the player chooses this, and the client should say it.
  - A joined call is a war, and it can last long after the player is back. The enemy may call its own partners, so one call can lead to wars with several nations. Without "only if attacked" a partner can take the nation into any war that it starts.
  - An accepted defensive pact or alliance brings calls. Together with a rule that joins, a proposal can lead to a war within minutes, with nobody asked. Each pact also delays a war of one's own by the notice, and an alliance shows the ally all that one sees.
  - An accepted peace gives back all land that the nation occupies of the other, and stops a siege that is almost done. An embassy shows rough figures to the other side.
  - A rule that refuses pays the usual price for each call that binds: relation, reputation and the pact.
  - A good relation can be made on purpose, for example with an embassy. A rule for one nation is safer than one for anybody.
- **Outcome:** each rule keeps the outcome of its last run and since when it has had it: done, nothing to do, stopped by a reserve, not enough stock, province lost, occupied, hungry, insolvent, nobody to train, offer open, offer taken back, no free offer, not allowed to buy because of a debt, building not possible here, or not possible now, unit not possible here, or no safe town. A rule for a lost province stays and says so. It can still be turned off.
- **Preview:** before a player saves a rule or a reserve, and for the list as it is, the game says what each rule would do if all of them ran now.
  - It runs every kind of rule at once, whatever minute it is, from top to bottom. So later rules see what earlier ones did, and a rule that is off does nothing. It says what each would order and what that costs, or why nothing happens.
  - It is exact for that moment: if nobody did anything else, the next run would do the same. What others do until then is not known, and the screen says so.
  - Nothing changes by a preview, and nobody else learns of it.
  - A weak army whose way back must wait until other units have theirs gets no answer yet.

### Historical events

[Events of history](world-and-history.md#historical-events) can happen in a match. Some ask a nation what it does.

- **The question** goes to the first actor of the event alone. The history panel shows the text, the sources, every choice with all its effects, which choice applies without an answer, and when. An answer cannot be taken back. Nothing recommends one, and nothing is won for having answered.
- **Without an answer** the default applies once the time is over, 12 real hours for the events so far. It is what the nation did in history, or the nearest that the choices have to it.
- **Past events** stay in the panel with their text, and with what was chosen if the nation itself was asked.
- **Others** hear of an event only if they take part in it, only once it has changed something of theirs, and not if it would give a secret away. They never hear that somebody was asked. The rule is under [What historical events show](anti-cheat.md#what-historical-events-show). So money, goods or relations can change with no event to explain it.
- **Bots:** easy and medium take the default at once. Hard and insane take the choice that is worth most to them, and the default if none is worth more.

### Alerts

A player can be told of four things while away. Each is chosen for email and for the browser on its own, on the account page, and counts for all matches. **Nothing is chosen for a new account**, so nobody gets an email without asking for it.

| Choice | Events |
| --- | --- |
| War | A war or a notice of war against the nation, a war that it joined, and a call to arms that waits |
| Siege | The capital or another town of the nation besieged |
| Insolvency | Insolvency and bankruptcy |
| Proposal | A proposal, or the question of a [historical event](#historical-events), that waits for an answer |

- **When:** what begins after the last visit, the last email and the choice of a kind. An event that goes on is told once, when it begins. A proposal or a call that is gone before the message leaves is not told.
- **Grouping:** the first event waits a minute for others. What has happened by then, in all matches, is one message. So 50 events in a minute send one.
- **Limits:** a player gets an email at most every 30 minutes, and at most 10 within any 24 hours. What happens meanwhile waits and comes in the next one. So others cannot flood somebody, whatever they do.
- **Quiet hours:** a player can name two times of the day and a time zone. In between nothing is sent, and what waits comes as one message afterwards. The clock of the player decides, also when it changes in spring and autumn: an hour that it skips is no part of the quiet hours, and one that it repeats is quiet twice.
- **Only while away:** no email tells of a match that is open in some tab. Whoever comes back before the message leaves gets none, because the [report](#while-you-were-away) tells it. Whoever has lost gets no more.
- **What an email says:** how often each chosen kind of event happened in each match, a link to it, and how to stop. It names no nation, place, player or match, see [anti-cheat.md](anti-cheat.md#what-an-alert-shows).
- **Stopping:** every email has a link that turns all emails off without signing in. The page asks for one click, because mail programs open links to check them. A choice counts at once, also for what waits already.
- **In the browser:** a notification shows while a match is open in a tab that the player does not look at. It has the same words, numbers, minute and quiet hours as an email. Each open match has its own. There is no limit beyond one a minute, because nothing leaves the computer of the player. Not told is a war that the nation joined, because the player usually did that. The game asks the browser for permission only when the player chooses something there. With the tab closed there is nothing, see [#120](https://github.com/dobizz/imperyalismo/issues/120).
- **Suspended and banned players** get no emails.

### The caretaker

After 72 hours without contact a caretaker bot (Medium) follows the standing orders and keeps the nation solvent. It never declares war or cedes land, and it hands back control at once. However long a player is away, the seat stays theirs. Only [leaving](#joining-late-and-leaving) or deleting the account gives it up.

- **When it comes:** once the match has gone on for 72 hours since the player last had it open, on any device. For one who never came that is since the start, and for one who joined late since then. A pause does not count, and looking at the lobby or the page of the match is no contact. An order of the player's [agent](mcp-server.md#agents-and-the-caretaker) that the match accepts is one. The number is `caretaker_after_hours` in `content/balance/bots.yaml`.
- **When it goes:** as soon as the player opens the match, before they see it, or in the tick in which an order of the player's agent is accepted. What it was thinking about is thrown away. A command that it gave just before still runs, like any that is on its way: normally within half a second, and at most 7 seconds later. It needs another 72 hours to come back.
- **The standing orders** run as always, whether it is there or not. It leaves the reserves in stock, orders nothing in a province where a rule builds, trades no good that a rule trades, and does not touch the rules. Only hunger may use the reserves.

| | The caretaker does | It never does |
| --- | --- | --- |
| Food | Builds farms and buys food when too little is made. For that it moves farms forward and takes back what waits for goods, and food that is for sale | |
| Order | Builds a governor's seat once the load is above the capacity | Grow: no other buildings, no research, surveys, training or spies. [Move the capital](#moving-the-capital), or cancel a move |
| Money | With a debt it sells what is beyond the stock that it keeps. From half of the credit limit on it takes back offers to buy, ends subsidies to minor nations, and sends one unit a minute home, the weakest first, until the income pays the debt back within a day. With an enemy near it does that only once the nation is insolvent, and then only as far as bankruptcy needs it. An insolvent nation also takes back what is paid for buildings, units, surveys and training | Give money or goods away, or spend them on what can wait |
| Army | Defends the towns, takes back those that enemies hold, recruits while an enemy is near, and brings home who runs out of supply. Marches that the player ordered go on | Attack a town of others, or disband anybody but for a debt |
| Treaties | Offers plain peace, and signs peace or a pact of non-aggression that costs nothing. It makes no peace while the nation holds more towns of the enemy than it has lost, and leaves alone what a rule tells to leave | Declare war, sign an alliance, a defensive pact or a vassalage, promise or pay anything, break a treaty, release a vassal, resign |
| Demands | Refuses every [peace conference](#peace-conferences) on the nation at once, because silence would give away what the enemy occupies | Accept a demand |
| Calls to arms | Nothing, and silence is a refusal. A rule of the player may still join | Join a war |

All other proposals, such as trade agreements, embassies and loans, stay open until they lapse. It does not vote in the Congress, so there silence counts as for a player who is away, and it leaves the questions of historical events alone, so there the default applies. It opens and joins no conference on others. An enemy can still conquer a province by holding it for two days: the caretaker is no better at war than a medium bot, and it gives nothing up of its own will.

The [report](#while-you-were-away) says that a caretaker looked after the nation and for how long. What it did is told there like anything else, and nobody else is told.

### Sieges

No command starts a siege. A nation besieges a town by presence: at least one of its land units that is not routed stands on the hex of the town or next to it, and it is hostile to whoever holds the town. The **holder** is the occupier if there is one, and otherwise the owner of the province. Ships, units [aboard](#navy) them, and civilians do not besiege. Nobody is hostile without [war](#war-and-peace), so no town is besieged without it.

| Town | Takes at least |
| --- | --- |
| Plain town | 2 hours |
| Town with a fort | 6 hours |
| Capital of the nation that owns and holds it, with or without a fort | 12 hours |
| Own occupied town, taken back | 2 hours |

- **Progress** is counted for each town and besieging nation. It rises by at most one tick in each tick, so nothing is faster than the table. The time that counts is what holds now: a fort that is finished during a siege makes it longer.
- **Pace:** weak besiegers are slower. Their power is the quarters of strength of their units at the town, and artillery counts double against a fort. It is compared with the walls, 2 quarters for a town and 8 for a fort, together with the garrison: the units of the holder and its allies on or next to the town that are not routed. From 200% of that the siege has the full pace, from 100% half, from 50% a quarter, and below that it stands still. Only quarters of strength are counted, never exact strength or morale. See [what a siege shows](anti-cheat.md#what-a-siege-shows). Several besiegers each count alone, against the same garrison.
- **Relief:** while the garrison and relievers are at least as strong as the besiegers, progress stands still. Without a besieger it falls 4 times as fast as it rose at the most, and at 0 the siege is forgotten.
- **Surrender:** when the time is full, the besieger occupies the town, and units of the former holder on the town's hex [rout](#rout-and-rally). If several finish in the same tick, the town goes to the one with the most power at it, and of equal ones to the nation that comes first in the match. All sieges of the town end.
- **Liberation:** an owner besieges its occupied town like anybody else, always in the time of a plain town. When it falls, the occupation ends. The walls of a fort still slow it.
- **Fort fire:** in each combat [round](#combat) a fort strikes one hostile unit on or next to the hex of its town that its holder sees, on land or at sea, chosen like the target of a unit, also without a siege. It strikes like a fresh unit of strength 16, and ships suffer half as much again. Nothing harms a fort. When the town falls, the fort strikes for the new holder.

The numbers are in `content/balance/military.yaml`.

### Occupation

An occupied province keeps its owner, people, buildings and queues, but gives its owner nothing:

- No taxes, goods or labour for the national stock. No construction, recruitment, training of workers or survey: the queues rest, orders can still be given and cancelled, and nothing is lost.
- It is cut off, and no way leads through it. Its roads and ports carry nothing.
- Its people are not fed from the national stock, and neither grow nor starve.
- It is no source of supply, no town to rout to and no home for [morale](#upkeep-and-morale).
- Its governor's seats do not count, its load does, and the owner still pays for its buildings. It does not rebel.

**Transfer:** a province that the same nation has occupied for 48 hours without a break becomes its own, at exactly that tick, also if it is the capital, also during a siege and whether or not anybody is there. See [changing hands](#changing-hands). Commands of that tick count first, so a peace in it still returns the province. A nation that loses its last province is [eliminated](#elimination).

- A nation that takes an occupied town from its occupier but is not at war with the owner gives the province back to its owner. Otherwise it becomes the occupier, and the 48 hours start anew.
- An occupied province that falls to nobody is no longer occupied.
- The hours are `occupation_transfer_hours` in `content/balance/military.yaml`.

The occupier gets no goods and no sight. The town is a source of land supply for its units, which eat from its own stock, a town to rout to, and a place where morale comes back at the slow rate. A nation whose capital is occupied is not eliminated: it is treated like one that has lost its capital. Its trade goes from its first province that is not occupied.

## Joining late and leaving

**Joining late:** a person can take over the nation of a computer player while a match runs, but only early.

- **When:** in the first tenth of its length, which is 16.8 hours, 33.6 hours or 3 days. A match without an end has the pace of one of 30 days, so it is open for 3 days too. A paused or [suspended](architecture.md#matches-of-other-rules) match takes nobody. Time is counted in ticks.
- **Which seat:** the game draws one at random among the computer players whose nations are still in the game, for everybody alike. Nobody can choose, also not with premium. If there is none, the match is full.
- **Who:** anybody for a public match, and with the invitation for a private one. The match counts towards the [active matches](monetization.md#what-is-sold). Nobody who has lost or left the match can join it again.
- **What one gets:** the nation as it is, with its money, units, debts, treaties, wars, research, standing orders and queues. Nothing personal comes with it: no private messages that an earlier player got or sent, nothing that they muted, and no [report](#while-you-were-away) of the time before. Messages to everybody can be read.

**Leaving:** a player can leave a match that runs or is paused, with a button that asks first. The safe answer has the focus.

- **The nation** goes on at once with a computer player at medium level. Nothing else about it changes, and nobody is told. The list of players shows a computer player from then on.
- **The player** can never come back to this match, not by its page, not with the invitation, and not to another seat. They see nothing of it any more, not even the results. The match no longer counts as active.
- **The host** can leave too. The match then goes on without a host.
- **A nation that has lost** has nothing to leave. While a match is starting, which takes a moment, nobody can leave.
- **Before the start** leaving is no farewell: the seat is free, and whoever left can join again. If the host leaves then, the match is cancelled.
- **Absence never costs the seat**, however long it lasts.

**Leaving or resigning:** after leaving, the nation plays on with all it has. After [resigning](#elimination) it has lost: it dismisses its army and becomes a minor nation. The player is out for good either way, but whoever resigned can read the results.

## Tutorial

A new player learns the game in a short match of their own, with a guide that says what to do next. It is offered once to a player without matches, and later there is a button for it in the lobby. Nobody has to play it. It costs nothing, needs no premium and never advertises it.

**The match is a real one.** The server runs it with the same rules, game data, speed and fog as any other, so what the player learns stays true. No time runs faster, and nothing is scripted: no attack or shortage is arranged. What an attack looks like is explained in words. A tutorial differs only in this:

- **Seats:** the player has England, and one easy bot has Portugal. Everybody gets the same nations, because the steps have to work: England has free land for a farm, is within its administrative capacity, and Portugal soon sells timber.
- **Alone:** it is private, has no invite code to give away, and nobody can join it.
- **One at a time:** who starts a tutorial while one goes on gets that one back.
- **Length:** two days, so whoever comes back the next day finds it. Then it ends by itself. The calendar has the pace of a match of 7 days.
- **Ending it:** the player can end it at any time. [Leaving](#joining-late-and-leaving) hands no nation to a bot here, because nobody else plays: the match is over at once, and the server stops it. There is no button to resign.

**It counts for nothing.** It takes no place among the active matches, whatever the limit, and starting it is never refused for that. It has no results, is not in the match history and names no winner. It raises no [abuse signals](anti-cheat.md#detection) and sends no alerts by email. So there is nothing to gain by winning one.

**The guide** has nine steps: a welcome, a farm for food, an offer to buy timber, a sawmill and then archers for the defence, what an attack looks like, load and capacity, a reserve for the standing orders, and the end, which leads on to a real match. It should take 10 to 15 minutes. That is short enough for one sitting, and no step waits for a building: an order counts as done when it is in the queue. That life goes on while one reads is a part of the lesson.

- **It only watches.** The player gives every order in the usual panels. The guide sees no more than the player's own view and the controls on the screen, and the server knows nothing of it.
- **Any order of doing things counts,** also what was done early or while the guide was hidden. What was done once stays done, also when the offer has traded or the unit has died.
- **If something is not possible,** such as a farm without a free place, the guide sends the player to another province or says so. Every step can be skipped, and the guide can be hidden.
- **The browser remembers the steps.** Losing that repeats hints and nothing else.
- **Its words are in the client** and not in `content/events`. Events of history appear in every match and in the encyclopedia and need a source. An instruction is no claim about history.

## Winning

### Elimination

A nation that a person or a bot plays can lose the game in four ways:

| Route | Condition |
| --- | --- |
| Military | No provinces left |
| Economic | [Bankrupt](#solvency), and the [liquidation](#liquidation) does not pay the debt |
| Diplomatic | Peacefully [annexed](#vassals-and-annexation) after at least 72 hours as a vassal, by treaty |
| Resignation | The player gives up, with a command that the client asks about first. The safe answer has the focus |

Whether a nation loses is decided once, at the end of each tick, for all nations together. If several routes apply, the first of these counts: diplomatic, resignation, economic, military.

**The player** is out of this match for good:

- The seat stays theirs, so they cannot take it or another one of the match again. All other commands are refused, and a bot of the seat stops.
- They are told how they lost, and see nothing of the match from then on: no map, no chat, no report. Whoever opens the match again sees how it ended for them, and who has won once somebody has.
- The seat no longer counts towards the [active matches](monetization.md) of the player.

**The nation** loses all that needs a player, in the same tick:

- Its standing orders, offers, research, queues, spies, subsidies, notices and calls end, with the usual refunds. Its treaties and proposals end without blame for anybody, vassalages too.
- Its army and navy are dismissed. Its sieges and its occupations of others end, so that land is free at once.
- If it has no land, its wars end as well, and what it still had is lost to everybody. Nothing of it is left.

#### A nation without its player

If the nation has land, which happens after a bankruptcy or a resignation, it goes on as **one** [minor nation](#minor-nations) with the same name, provinces and buildings. It follows all rules for those, and these besides:

- **Everybody knows it**, because everybody knew the nation. So it is in the list of each player at once, with a favour of 0.
- **It keeps** its money and goods, which go to whoever it joins. Its debt is written off.
- **Its garrison** is new, as many units for each province as with any other. What it sells follows its land at that moment.
- **Trade is open:** tariffs and embargoes between it and others are gone.
- **Wars** that players have with it go on, so that nobody loses what it has fought for. Those with other minor nations end. It accepts peace at once. Whoever is at war with it at that moment and then takes land from it pays no penalty for a conquered minor nation.
- **Occupied land** stays occupied, and a [peace conference](#peace-conferences) on it goes on.
- Spies who are at work in it finish their mission. New ones cannot be sent.
- It never becomes a player nation again. It does not count for the last nation standing.

#### The last nation standing

As soon as only one nation with a seat is left, it wins and the match is over, in any match type. There is **one winner**: allies do not win together, and minor nations do not count.

- **Several in one tick** all lose together. If that would leave nobody, the best of them wins instead of losing: one that has land goes before one that has none, then one that did not resign, then the one with more provinces, then with the higher reputation, then the one that comes first in the match.
- **A match with one nation**, as in development, is not won by being alone. It is over, without a winner, when that nation loses.
- **It goes before the time.** If the last rival loses in the last tick of a timed match, the match ends with a last nation standing.
- After the end no command runs and no tick follows.

#### When the time is up

A match of 7, 14 or 30 days ends with its last tick, however many nations are left. The time is counted in ticks, so a pause does not shorten a match.

- **The last tick is a whole one.** Commands in it run, and nations lose in it as in any other. Only after all of that the scores of those that are left are worked out, exactly and for this moment.
- **The winner** is the nation with the best [score](#score). There is always exactly one, because ties are broken.
- **A match with one nation** has no winner then either.
- A match that a server finds past its last tick ends with the next one.

### Results

Once a match is over, everybody who has a seat in it can read the results, also those who lost early. Those who [left](#joining-late-and-leaving) cannot, and those who joined late can. A free account can do so for [30 days](monetization.md#what-is-sold):

- **The ranking.** Nations that are still in the game come first, in the order of their scores. Below them are those that lost: whoever held out longer is ahead. Nations that lost in the same tick share a rank, and the next one is as much lower as there are nations ahead of it: 1, 2, 2, 4.
- **The exact scores** in each category and their sum. A nation that has lost has 0 in all of them, because only nations in the game are measured. The scores of a last nation standing compare it with nobody but itself: it has full points in each measure in which it has anything at all. They say nothing about how close the match was.
- **How each nation lost**, and when.
- **A timeline** of what was public when it happened, which is losses, annexations and the resolutions that the Congress adopted, and of the total score of each nation after each day of 24 hours. The newest 60 days and the newest 60 resolutions are kept.

Nobody sees any of this before the match is over. See [what the results show](anti-cheat.md#what-the-results-show).

### Score

When the time of a match [is up](#when-the-time-is-up), the highest total wins. Each category gives 0 to 1,000 points, and the total is their sum.

| Category | Made of |
| --- | --- |
| Economy | Net worth 40%, income 30%, food security 15%, luxury supply 15% |
| Diplomacy | Reputation 30%, active treaties weighted by partner size 25%, vassals, annexations and minor nations that joined 25%, congress wins 20% |
| Military | Army and navy strength 40%, war contribution 40%, defended borders 20% |

**How points are worked out:** for each measure in the table a nation gets the share that it has of the largest value of any nation, times the weight of the measure. So a nation with half of the largest net worth for each province gets half of 40%, which is 200 points. A value below 0 counts as 0, and if nobody has more than 0, nobody gets anything for that measure. Each category is rounded down once, at its end. Only nations with a seat that are still in the game are scored and compared: no minor nations and none that has lost.

- **Size counts for each province of the start.** Net worth, income, strength and defended borders grow with the land that a nation has, and the nations of 1500 have from 4 to 19 provinces. So these four are first divided by the number of provinces that the nation had at the start. What counts is what became of a nation, not how large it was. Land that it gains still counts in full, and land that it loses is missing.
- **War takes a real war.** All points for war contribution take at least 300 war points. If the largest value is lower, each nation gets its share of 300. Otherwise a skirmish would count as much as a conquest in a match in which nobody else fights.

**The measures:**

| Measure | What counts |
| --- | --- |
| Net worth | Money less the debt, all goods, and what the finished buildings of its provinces cost |
| Income | The average income per hour, which also sets the [credit limit](#solvency): taxes and coins, but no trade, gifts or loans |
| Food security | How many hours the food in stock lasts for its people and units, up to 24 |
| Luxury supply | The luxuries in stock, up to what its artisans and masters use in 24 hours |
| Reputation | From 0 to 100 |
| Active treaties | The people of each partner. A partner is another nation in the game with which it has an embassy, a trade agreement or a pact in force |
| Vassals, annexations and minor nations that joined | One for each vassal that it has, for each nation that it has annexed, and for each [minor nation](#minor-nations) that has joined it. A minor nation that lost its land to war counts for nobody |
| Congress wins | One for each [win](#congress) |
| Army and navy strength | The strength that its units on land and at sea have now, without merchant ships |
| War contribution | Its [war points](#peace-conferences) in all wars of the match, those that are over and those that go on |
| Defended borders | One for each of its provinces that borders on water or on land that is not its own, is not occupied, and has a fort or one of its land units in it |

- **Goods have the reference price** that a [liquidation](#solvency) starts from, never a market price. Otherwise two friends could trade one unit at a fantastic price and be rich.
- **What is set aside is still its own:** open offers, what it has promised in proposals and treaties until it is handed over, what it has paid for buildings, surveys and recruits that are not ready, and cargo on its way to it. The cost of units that are ready counts no more: they are in the military score.
- **Borrowed money makes nobody richer.** All that is still to be repaid on loans is taken off, with the interest. The lender gets it back in its net worth only as it is paid.
- **Several treaties with one partner count once.** Its own vassals count as vassals and not as partners. Payments, subsidies, loans and embargoes are no partnership.
- **War points** follow the rules of peace conferences: at most 100 against one enemy in one war, and none for a town that was lost again. They stay when the war ends.

Ties are broken by the higher lowest category, then reputation, and then the nation that comes first in the match. Balanced nations are therefore favoured.

**During play** the server works out the scores every hour. Players see the result when it is 6 hours old, as a word for each category of each nation, and nothing in the first hours:

| Word | Points |
| --- | --- |
| Trailing | Below 200 |
| Weak | 200 to 399 |
| Average | 400 to 599 |
| Strong | 600 to 799 |
| Leading | 800 and more |

A player sees its own nation in the same way and no better, because the exact share would tell how strong the hidden army or treasury of the leader is. There is no total and no order within a word. A nation that has lost is left out at once. The weights, the limits and the hours are in `content/balance/score.yaml`.

### Seasons

A match without an end is over only when one nation is left. So that there is something to win before, it has seasons of 30 days, counted in ticks like the length of a match.

- **At the last tick of a season**, after everything else in it, the nations with a seat that are still in the game are put in order by their [scores](#score) of that moment, with the same rules for ties. So each has a place of its own.
- **The ranking shows 6 hours later**, like the words above, and is the same for everybody. Until then nothing says that it is there.
- **Only places are published**: no points, no words and no distance between two places.
- **A nation that has lost**, before or after the ranking shows, is left out of all of them. The others keep their places, so a gap stays: 1, 3, 4.
- **The newest 12 seasons** stay visible.

A place gives nothing in the match, and the next season starts from where the last one ended. A timed match has no seasons, because its [results](#results) rank it. The length of a season is in `content/balance/score.yaml` too.

## Bots

A match has up to 16 seats, filled with any mix of people and bots.

| Level | Decides every | Behaviour |
| --- | --- | --- |
| Easy | 60 s | Local goals, slow to respond, rarely attacks first |
| Medium | 20 s | Balanced economy, honours treaties, defends well |
| Hard | 5 s | Plans trade and war together, scouts, exploits weak neighbours |
| Insane | 1 s | Longer planning, coordinated fronts, active diplomacy and espionage |

All levels play with the same brain and differ in how it plays, for example in these points. An unknown level and a nation that a person has left play like medium. The numbers are in `content/balance/bots.yaml`, as `bot_<level>_*`.

| | Easy | Medium | Hard | Insane |
| --- | --- | --- | --- | --- |
| Research must pay within | 24 h | 72 h | 120 h | 168 h |
| Soldiers at peace, and once the land is full of buildings | 2%, 2% | 4%, 4% | 5%, 10% | 5%, 20% |
| Garrisons | Capital | And borders | Every town | Every town |
| Offers embassies | To nobody | To neighbours | To all | To all |
| Starts a war | With a cause and three times the power | With a cause and twice the power | Also without a cause, with 2.5 times the power | Also without a cause, with twice the power, and sooner again |
| Towns attacked at a time | 1 | 1 | 1 | 3 |
| Artisans and luxuries once the land is full | No | No | No | Yes |
| Spies | 0 | 0 | 0 | 4 |
| Answers a historical event | As history did | As history did | By its own gain | By its own gain |

**Leanings.** A bot also has the taste of its nation, at every level: some sell more, some look for a war, some avoid one, some talk to more nations or study more. [Which nation has which](world-and-history.md#leanings-of-the-bots) comes from the policy of the state around 1500. A leaning shifts a few of the numbers above, in `content/balance/leanings.yaml`. For example, expansion attacks without a cause at every level, and caution asks for higher odds and a better reputation first. It is no bonus and does nothing for a person who plays the nation. It should make a nation neither stronger nor weaker, and [measurements](architecture.md#leanings) say how far that is true.

**No level cheats.** All receive the same fog-filtered view and the same resources as a person.
