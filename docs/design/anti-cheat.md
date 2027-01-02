# Anti-cheat

## Principle

**The client is untrusted, so it is never given a secret and never asked for a fact.** Assume each player runs a modified client that shows every byte received and can send any message.

Two rules follow:

1. If a player may not know something, the server does not send it. Hiding it in the UI does not count.
2. Clients send intentions ("build a farm here"). They never send results, amounts owned, positions or times.

## Threats

| Threat | Prevention |
| --- | --- |
| Map hack | Hidden data never leaves the server |
| Spoofed resources | No message can state a balance; the server computes all of them |
| Double spending | Commands run one at a time in the match goroutine; costs are escrowed |
| Replayed or duplicated commands | Unique `client_command_id` per player; repeats return the first result |
| Commanding others' units | Ownership is checked against the session, never a field in the message |
| Negative or huge amounts | Range checks and overflow-checked arithmetic |
| Speed hack | Only server ticks advance time |
| Command flooding | Token bucket per seat, shared by its browser and MCP connections, and limits on opening sockets; see [rate limits](architecture.md#rate-limits) |
| Stolen session | HttpOnly cookie, single-use socket ticket, session list with revoke |
| Multiple accounts, collusion | Detection and review; see below |
| Unlicensed automation | Rate limits and signals; the MCP server is the permitted route |

## Fog of war

Each nation has a visibility level for every hex:

| Level | Player receives |
| --- | --- |
| Unexplored | Nothing, not even terrain |
| Explored | Terrain and the last-seen state with its age |
| Visible | Current units and buildings |

Vision comes from units, towns, ships, spies and allies. A spy that has scouted a province shows exactly its hexes for a limited time. `sim/vision` builds a **separate message per nation from an allow-list**: a new field in world state is not sent until someone adds it deliberately. A test fails for a field in world state without a recorded decision to send or withhold it.

- A nation always sees its own units, towns and provinces, and some way around them. Terrain does not block sight. The ranges are in `content/units` and `content/balance/vision.yaml`.
- The last-seen state is what was true when the hex was last visible: its owner and the foreign units on it. It stays, right or wrong, until the hex is visible again.
- The step of a foreign unit is sent only while the hex it is stepping to is visible to the viewer. Its route and goal are never sent.
- A foreign unit that the nation watched move away is not remembered where it was. One that was lost from sight is, even if it is visible again elsewhere: that it is the same unit is not revealed.
- When a foreign unit disappears from view, the player is not told whether it died or went away.
- Allies [share](gameplay.md#shared-vision) what each sees by its own units, provinces and towns, and nothing else. What that means for each secret is [below](#what-an-alliance-shows).
- Views use content keys, never the server's IDs, and list units in an order that does not depend on those IDs.

### Entity IDs

A player names a unit by an ID that belongs to that player alone.

- An ID is a number that counts the units this player has seen, encrypted together with the player's nation. The key is drawn from the random stream of `vision` and saved with the match. So IDs look random, never repeat, never match between players, and do not depend on what a player cannot see.
- A player's own units keep their IDs. A foreign unit keeps its ID only while it is visible at the end of every tick. Coming and going within one tick changes nothing, because nobody sees it.
- Last-seen units have no ID. The player can see where they were, but cannot ask the server about them.
- Offers in the world market have IDs of the same kind. Each nation counts only the offers that it was ever allowed to see, so an offer for others leaves no gap.
- An ID that is invented, stale, another player's, or of a unit out of sight gives the same answer: `INVALID_TARGET`.

### Side channels

Removing hidden units is not enough. Each leak below has at least one test that fails when its rule is broken. They are listed by row in `server/internal/sim/vision/sidechannels_test.go`, where a check fails for a row without a test, so add both together.

| Leak | Rule |
| --- | --- |
| Sequential IDs reveal how many units exist | Each viewer gets their own random entity IDs |
| Following one unit by ID through fog | It gets a new ID each time it re-enters vision |
| Error text ("blocked by enemy fort") | Hidden and nonexistent targets give the identical `INVALID_TARGET` |
| Paths bending around unseen objects | Paths are planned only with what the nation knows. The real map is consulted only for the next hex, next to the unit |
| A unit follows its target through fog | Orders know a target by its number in the nation's own view, which ends when it goes out of sight. The units then go to where it was last seen |
| A full hex or a unit that reacts reveals others | Only own units count for the stacking limit, and units react only to what their nation sees |
| Orders and stances of a unit in sight | Sent only to its owner |
| What a unit in sight had when it was new, and whether it lacks gunpowder | Sent only to its owner. The first would tell which technologies its nation had |
| Recruitment and the reach of supply | Sent only to the nation itself. The reach follows from its own provinces, the towns it occupies and the map as it knows it, with unexplored hexes at their guessed cost, so it says nothing about hidden land or units |
| Morale and strength of a unit in sight | Morale is sent only to its owner. Of the strength others get the quarters that are left, see [below](#what-a-fight-shows) |
| Whom units strike, and how a unit went | Sent only to the owner of the unit that struck or is gone, and only about a target in its view, see [below](#who-strikes-whom) |
| A strike that is left out tells that its target fell | No strike is told near a foreign unit that has just gone out of view, whatever became of it, see [below](#who-strikes-whom) |
| Luck in a fight tells that others fight elsewhere | Strikes draw from no shared sequence. Their luck follows from a secret of the match, the tick, the hexes and the nations |
| How soon a unit starts tells how busy others are | Each nation has its own budget for planning ways. A nation's own long searches delay its own later units, which an observer of those could notice; it says nothing about the map or about anyone's units |
| "Why can I not build here?" reveals a deposit | A deposit that the nation has not found is treated as missing |
| A survey reveals a deposit before it ends | Its cost, time, progress, answers and refusals do not depend on the deposits |
| Another nation's surveys reveal where the minerals are | Surveys and findings are sent only to the nation that made them |
| Numbers of building orders reveal what the last owner ordered | They start again when a province changes owner |
| Load or unrest tells how another nation is doing | Only the owner gets them. Others learn at most that a province in sight has another owner |
| Units aboard reveal where an army is | Others are told nothing of them: no unit, place in a stack, sight, refusal or ID, see [below](#what-embarking-and-landing-show) |
| Build refused because of an unseen unit | Accept, then resolve on arrival |
| A loan or subsidy tells about the other nation's treasury | Only the facts of the contract, and to a lender whether its borrower is insolvent, see [below](#what-a-loan-or-subsidy-shows) |
| A refused loan reveals the other side's debts | The limit is on what a nation borrows and only that nation is told. Its own open proposals count, so a lender's acceptance never fails for it |
| An embassy tells too much about its host | Rounded figures, once an hour, see [below](#what-an-embassy-shows) |
| A refused agreement reveals the other side's treaties | Refusals are only about the two nations' own embassy and trade agreement, which both know |
| A failed treaty reveals an empty treasury | Only the side that cannot pay gets an answer; the other sees an open proposal |
| Treaty numbers reveal how much others negotiate | Each pair of nations counts its own |
| A refused technology treaty reveals what the other nation knows | Only the side that already knows the reason from its own nation is told; the other sees an open proposal |
| Spies, missions and counter-spies of others | Never sent. The victim is told of a caught spy only, see [below](#what-spies-reveal) |
| A refused mission reveals what is hidden | The mission starts and finds nothing, or the answer is that for a missing target |
| Research, queue and knowledge of others | Sent only to the nation itself. The discount is the one exception, see [below](#what-discounts-reveal) |
| Market offers reveal location or wealth | Show only good, side, price, quantity and nation |
| An offer for certain partners reveals a secret deal | Only the partners see it, and not who else may take part. Nothing says that it exists |
| Public prices reveal secret trades | Only trades between two offers that were open to everyone count |
| Cargo reveals who trades with whom | Only the buyer sees it. The seller sees its offer shrink and the money come in. Who captures it is not told whose it was, see [below](#what-a-blockade-and-a-raid-show) |
| Tariffs and embargoes between others reveal their relations | A nation sees only its own and those against it |
| A refused offer reveals a stock | Only the nation itself learns that it lacks something |
| Travel time reveals borders, units or blockades | It depends only on the terrain between two towns. A blockade and a fleet in the way do not change it |
| A blockade or raid reveals ships or ports out of sight | Only the two sides are told, and no more than what happened to them, see [below](#what-a-blockade-and-a-raid-show) |
| War points or demands in a peace conference reveal hidden units or land | Points count only what both sides can know. A conference is told only to the sides of the war, see [below](#what-war-points-and-a-peace-conference-show) |
| A move of the capital, or where it is now | Sent only to its nation. Others can conclude it only from a siege, a peace conference or cargo of their own, see [below](#what-a-move-of-the-capital-shows) |
| Scores reveal army size | Broad bands, 6 hours old, also for the own nation, see [below](#what-the-scores-show) |
| A historical event tells which of its conditions held | Only actors hear of it, and others than the one that is asked only if no condition is a secret and it has changed something of theirs, see [below](#what-historical-events-show) |
| A question, or the answer to it, tells what another nation decides | Sent only to the nation that is asked |
| A refused answer to an event reveals that it asks somebody else | An event of another nation, one that does not exist and one that is over give the identical `INVALID_TARGET` |
| Sounds or alerts from hidden places | Sent only when the source is visible |
| An email tells more than the game, or tells somebody else | Only numbers by kind from the player's own journal, and no names, see [below](#what-an-alert-shows) |
| Online status | Never shown to rivals |
| An agent's connection or activity is visible to others | The label of a seat says only that its player [has granted an agent to play](mcp-server.md#what-others-see). It depends on the grant alone, and stays during a pause |
| Pages, cursors or sizes of an agent's answers count something hidden | They are made from the player's view alone, after it is finished. A cursor names only the last entry that the agent got, see [mcp-server.md](mcp-server.md#pages) |
| An error of an agent's tool reveals a match, a province or a grant | One answer for every match that the agent may not read, and one for every province that the player does not know |
| An agent learns of a change before a browser could, or by asking more often | It gets the view that a new socket would get, made once per tick after the browsers were shown it |
| An agent that reads counts as its player being there | Reading is no visit: a caretaker stays, and nobody is told |
| A dry run of an agent tells what is hidden, or lets it probe without a trace | Only commands whose result follows from what the player sees can be tried. A hidden and a missing target get the same `INVALID_TARGET`. A dry run costs more of the seat's limits than the command, and aiming at such targets gives the same signal, see [mcp-server.md](mcp-server.md#dry-runs) |
| A repeated order of an agent tells what somebody else has ordered | The ID of an order is looked up only among those of the own seat. One that another seat has used is as good as new |
| What an agent asks its player to confirm is seen by others | It is kept outside of the match until the player confirms it, see [mcp-server.md](mcp-server.md#ceding-land) |
| What an agent reads of the chat tells of messages or mutes of others | It gets what a new socket of its player would get, and no count, number or cursor that depends on more, see [mcp-server.md](mcp-server.md#reading-the-chat) |
| A message shows that an agent wrote it | Nobody is told, or it would say when the agent is active, see [mcp-server.md](mcp-server.md#messages) |
| Map seed | Never sent before the match ends; it would reveal all deposits |
| Replays | Available only after the match ends |
| State hashes | They come from the whole hidden state, so they stay in the database and with the operator. No message or view has them |
| Logs, metrics and debug endpoints | Not reachable by players; admins in a match cannot inspect it |
| Message size or timing | Fixed send cadence; nothing is sent about changes in hidden places |

### What spies reveal

A mission tells its owner something on purpose: the report says whether it worked, failed or found nothing. Everything around it must stay silent.

- **Before the mission:** a hidden and a missing province get the same refusal. A nation that does not know the technology is no reason to refuse a theft. That comes out only in the report, and only if the spy does its work.
- **Chances:** the shown chance of success is the one used and has no hidden part. The chance of capture is shown without counter-spies and is labelled as the least it can be.
- **After the mission:** the victim is told only of a spy that it caught. A sabotaged building shows that it was sabotaged, without a culprit.
- **What remains:** a nation that loses many more spies than the shown chance can conclude that the target has counter-spies. This is intended, and costs spies to find out.
- **Draws:** each mission has its own random numbers, made from the tick, the nation and the number of the spy within its nation. What others do never shifts them.

### What discounts reveal

A technology costs 10% less for each neighbour and treaty partner that knows it, up to 50%, and the player sees the percentage. This is a small, intended disclosure: a nation learns how many of its contacts know a technology, up to five.

- It is not told which of them do. A nation with a single contact can tell, and so can one that watches the number while a treaty begins or ends.
- The numbers are counted once in an economy tick, for all nations at the same time, so they do not tell the moment at which somebody learned something.
- Nothing is said about nations that are no contacts, nor about anyone's queue or progress.
- A treaty with a technology tells the other side something on purpose: whoever offers it knows it, and whoever asks for it does not.

The non-interference test changes what others know and research, but only in ways that leave these numbers the same.

### What an embassy shows

An embassy discloses, to each of its two nations, six figures about the other: the number of its provinces, its population, its money, its income per hour, its soldiers and its warships. Money is 0 for a nation in debt, and nothing says which. Each figure is rounded to one significant digit, and all are taken at the same time, once an hour. Nothing else about the host is sent: not where anything is, not its stock, debt, research, spies, offers or treaties. Nations without the embassy get nothing.

From this a player can work out more than the figures:

- Counts below 10 are exact, such as a navy of 3 ships or a nation of 7 provinces.
- A figure that changes from one hour to the next shows that the number has crossed the middle between two rounded ones, so at that moment it is known almost exactly. Watched over many hours, this gives the direction and rough size of what comes in and goes out.
- A player can probe a treasury that is near such a middle, by paying the host, and see at the next hour whether the figure moved.
- With income, a player can estimate how long a host takes to afford something.

It cannot be used to watch single trades or recruits, and several embassies with one host show the same. An embassy also makes the two treaty partners, so it counts for [discounts](#what-discounts-reveal).

### What relations and treaties show

- **Reputation is public:** every nation is told that of all others with its causes and points. A cause says that a nation broke a treaty, refused a call or did not pay a loan, but not with whom. A loan or pact that nobody else knew of can come to light this way, without the partner.
- **A relation** and its causes are told only to the two nations that it is between. That two others are close or hate each other is never sent, nor that anything changed there.
- **An embargo** that was promised in a treaty is a cause in the relation with the nation that it is against. So that nation learns that the closed trade was promised to somebody, and not to whom. An embargo that a nation sets by itself is no cause.
- **Treaties and proposals** are told only to their two nations. Both get the same terms, dates and what is done. Their numbers count only what is between the two.
- **An acceptance that fails** changes nothing in the view of the proposer. The one that accepts gets the result of the command and no more. What the other side has set aside, has or lacks is never in the view.
- **A proposal that is gone** is only gone. The view does not say whether it was declined, withdrawn or lapsed, but the tick tells the last, and a declaration of war is public.
- **Causes that fade** do so for all at the governance tick, so their change says nothing about anyone.

The non-interference test gives others secret treaties, proposals and relations. `TestPlantedLeaksAreFound` shows the relation between two others, and how many treaties others have.

### What the chat shows

- **A private message** goes only to the sockets of its two players. Nobody else gets a message, a gap or a number that would tell of it: the protocol has no message numbers.
- **A sender** gets the message back and the answer as soon as it is saved, before the server looks at who else gets it. So the answer and its time are the same whether the other player is there, is away, has muted the sender, or is a bot. A client is never told that a message was seen, received or muted.
- **A mute** is told only to the player who asked for it.
- **Unknown nations** and the player's own give `INVALID_NATION`. Which nations take part is public.
- **The time of a message** is in it. That somebody wrote just now tells that they were there, which writing always does.
- **The limits** are those of the seat, and depend only on what it sent. All messages of a match are saved one after the other, so a slow database delays everyone, whoever wrote.
- **Text is untrusted** everywhere: the server removes characters that hide or turn text, and the client shows the rest as text only.

### What a loan or subsidy shows

Both nations of a subsidy or loan see the same facts of it: what is paid, what is left, when the next instalment is due, since when it is late and whether it is in default. Nobody else learns that it exists. This discloses to the other side:

- **A late instalment** tells that at that hour the free stock of the good, or the treasury less the debt, did not cover it. An instalment that is paid tells that it did. Neither tells the number.
- **A debt that is due at once**, after a default or a broken treaty, is paid with whatever the treasury holds above 0 at each hour. So the lender sees exactly what was taken, which until the debt is paid is all that the borrower had then.
- **Insolvency:** the lender of a loan is told while its borrower is insolvent, as creditors are. It learns nothing else of the treasury: not the debt, the income or the limit. The receiver of a subsidy is not told.
- **Elimination:** the contracts of a nation that has [lost](#what-an-elimination-shows) disappear.

A nation chooses to owe: it proposes or accepts each contract.

### What an elimination shows

Everybody in the match is told [which nations have lost](gameplay.md#elimination) and when, and which of them are minor nations now. Everybody knew these nations, so that tells of no new one.

- **How it lost is told to its own player alone**, in the last message of the socket and later in the lobby API. No other player, view, alert or report says whether a nation went bankrupt or resigned.
- **What others can conclude:** a nation that was annexed is public anyway. One that is no minor nation afterwards had no land. One that is had land, so it went bankrupt or resigned. A lender who knew that it was insolvent, or a player who has watched its public offers vanish, can guess which. We accept that.
- **From the minor nation** others learn what any minor nation tells: what its land suits, by its offers. Its money, stock and garrison stay hidden, and so does the debt that was written off. Whoever it joins gets the rest of its money and goods, and sees them then.
- **A liquidation that works is told to nobody else.** Offers that were open to others vanish, as they do for many other reasons, see [the limits we accept](#limits-we-accept). The sale is not in the volume or the price of the market. A lender sees that its borrower is no longer insolvent.
- **The player who has lost** gets no view after that tick, no chat and no report, so nothing of the match can be passed on to those who still play. The server closes the socket and gives out no more tickets. The seat stays taken by the account, so it cannot come back through any seat. This is in the database and in the snapshot, so it survives a restart.
- **The answers** to a ticket and to joining tell only the own loss.

The non-interference test compares worlds in which nobody loses. The message about a nation that has lost has only its key and the tick, so it cannot tell how. The tests of the gateway check that nothing follows the last message to a player who has lost.

### What joining late and leaving show

- **Nobody is told** when a player [leaves or joins late](gameplay.md#joining-late-and-leaving): no message, no event, no word in the report. The list of players shows who has which seat now, as it always does, so whoever compares it learns that a seat has passed on. That a nation suddenly plays like a computer player can be seen too. We accept both.
- **Outsiders** learn of a public match that can be joined late what the list says of any open match, and that it is in progress. They see neither its tick nor who has which nation. The last moment to join tells roughly how old it is, and that nobody can join shows that no seat is left or that it is too late.
- **A private match** gives everybody without the code the same 404 as a match that does not exist, also those who have left it.
- **Having left** is told only to whoever left, by 409 `left_match`.
- **The next owner** of a seat learns what the nation knows, which includes proposals and treaties that the earlier player signed. They get none of its private messages, whom it muted, when it was last there, results of its commands or what the report said about the time before.
- **A player who has left** gets nothing more. The socket closes, tickets that were not used are void, and no new one is given out.

**What we accept:** a player who has left knows secrets of a nation and can tell them to others, like any friend who looks at a screen. A second account can join where the first one has left; [detection](#detection) looks for those. The seat is drawn, so nobody can count on getting a certain nation, for example the one that a friend has just left with an order to help them.

### What a fight shows

A player sees how many quarters of its strength a foreign unit in sight has left, rounded up. This is a small, intended disclosure, so that a player can tell a worn unit from a fresh one.

- The quarters are counted from what the unit had when it was new. They do not tell the number itself, nor what technologies have added to it.
- Morale is not shown, because it would tell that a nation cannot pay its army. Last-seen units show neither.
- What the player's own units lose is exact. From that a player can work out roughly how strong and willing the ones that strike them are.
- Units choose their targets only by what their nation sees, also among the quarters.
- A foreign unit that falls looks like one that went out of view.
- That a foreign unit is routed is not said. Others see only that it moves away, and do not learn whether it was told to. So they can guess that its morale is gone.
- The client [marks fights](architecture.md#marking-fights) from the view alone, in pictures and sounds. A mark names only units in the view or the player's own that are gone. There is none for a foreign rout or for a foreign unit that is gone.
- A routed unit flees by what its nation sees and knows, so a unit hidden from that nation cannot be found by the way that it takes. Another player who sees the flight may guess something about what the fleeing nation knows, as with any order that it gives. So the non-interference test keeps the units of others near the player from fleeing. The searches for those ways do not count against the budget for orders, or hidden units that flee would delay the ones that others see.

### Who strikes whom

After each round of combat a player is told whom its own units struck, in `strikes`, and of each own unit that is gone how it went, in `lost_units`: it fell, starved, was disbanded, or went down with its ship. Nobody else is told either, neither the owner of the target nor an ally. Nobody is told that something was left out.

- **Why it tells nothing new:** a unit chooses its target only by what its nation saw, and by rules that are public. The player knows what it lost, too. So it could work out both, and is spared the guess.
- **After the round:** a strike is told only if its target is in the player's view once the tick is over, with its ID in that view. The view before the round would name a unit that the player sees no more, and tell that it was struck in the moment in which it went.
- **The silence near a unit that is gone:** to leave out just that one strike would tell the same. A unit strikes whoever is in reach, so if an enemy still stands next to it and no strike is told, it struck the one that is gone. Therefore no strike is told for an own unit within 2 hexes of the place where a foreign unit was seen that went out of view in the tick of the round. 2 hexes are as far as two units can be that were next to each other, if both moved. It does not matter whether that unit fell, left, boarded a ship or was struck at all, or whose it was. So the silence follows from what the player sees and says nothing.
- The [points of a war](gameplay.md#war-and-peace) do tell a nation that a unit fell to it, and always have. The strikes add nothing to that.
- **Strikes of forts** are not told, and a unit that changes its owner in the tick is left out.
- **Only in a delta:** both are events, not a part of what is. A snapshot has neither, so bots and agents, who read snapshots, get neither. A player who was away gets neither. A client that is behind gets the strikes of the last round alone, judged by the view that it gets with them.
- A nation that is gone is not told how its units went, nor is one whose units go to an heir.

**Not built, and for the owner of the game to decide:** strikes of foreign units are not told, neither those on the player's units nor those between others ([issue 138](https://github.com/dobizz/imperyalismo/issues/138)). A strike on an own unit could come from a unit that the player does not see, so it must be left out, and the silence would say that there is one. Strikes between others tell whom a nation sees and what it has ordered. Whoever builds them must decide whether a player may know that.

`TestStrikesAreForTheOwnerOfTheStriker`, `TestHowAUnitWentIsForTheOwner` and `TestAStrikeDoesNotTellThatItsTargetFell` check these rules, and `TestPlantedLeaksAreFound` shows that the non-interference test notices when one is broken.

### What embarking and landing show

Only its owner knows who is aboard a ship. To all others a ship with units aboard looks and acts like an empty one.

- A unit that goes aboard disappears like one that goes out of sight. A player who sees it stand next to a ship and then sees it no more can guess where it is. It may also have fallen.
- A unit that lands is a new unit to others, with a new ID. A player who sees units appear next to a ship can guess that it brought them, but not whether it has more aboard, or that they are units that were seen before.
- A ship that sinks looks the same with and without units aboard.
- The nation has less capacity to carry goods while its merchant ships are loaded. That is a part of its economy, which others learn of only through what it offers to them.

The numbers of the ships that carry, and how many, are public content.

### What a siege shows

- **Who occupies a town** is seen by everybody who sees the town, and remembered like its owner, right or wrong, until the town is visible again.
- **The holder of a besieged town and each besieger** are told the progress, the time needed and the pace of that siege, each besieger only of its own. Nobody else is told anything.
- The holder therefore learns which nation besieges it, also if it sees none of those units: some see further than the town or the garrison does.
- The pace follows from the units on both sides of the town, of which a side may not see all. So it tells roughly how strong the other side is there, in the quarters of strength that [a fight shows](#what-a-fight-shows) anyway. A besieger may learn from it that a garrison or a fort that it does not see is there.
- The time needed tells the besieger whether the town has a fort and whether it is a capital. Fort fire tells the same.

### What a move of the capital shows

Where the capitals are at the start is public content. That a nation [moves](gameplay.md#moving-the-capital) its capital, and that it has done so, is told to nobody else. No message names the capital of another nation. We accept that three things follow from where it is now, all of them told only to those whose own business it is:

- **A besieger** is told the time that its siege needs, which is longer for a capital, as [above](#what-a-siege-shows). When a capital moves during the siege, the time changes.
- **An enemy in a war** gets more [points](gameplay.md#war-and-peace) for a capital that falls, and is told what each province that it demands costs, which is more for the capital.
- **A buyer** is told when its cargo arrives, which says roughly how far the capital of the seller is.

The refusal of an order to move is the same for a foreign, a free and a missing province. The non-interference test gives rivals another capital and a move under way, and the player gets the same bytes.

### What a blockade and a raid show

- **A blockade** is told to the owner of the port and to the blockader, once it is complete. Nobody else is told anything, nor is anybody told that one begins.
- The owner learns who blockades it, also if it does not see the ships. Of a harbour without a port it is told nothing.
- The blockader is told of every harbour that it holds, and that it is not known whether there is a port. So it does not learn where the ports are, unless it sees them.
- **Command of the water** depends on ships that a side may not see. A nation whose fleet lies at a harbour and does not blockade it can conclude that hostile warships as strong as its own are within two or three hexes of its ships. Every warship sees 3 hexes over open water anyway.
- **A raid** is told to the buyer and to the raider. A nation whose cargo is captured learns that a hostile fleet lies on the way, but not where. That is the point of a raid, and there is no way to hide it. It learns whose fleet only if it sees one of the ships near the cargo.
- The raider learns that an enemy had bought the goods, how much, and roughly where the cargo was, from where its own fleets are. It is not told which enemy, or who sold them. With a single enemy it knows the first.
- **Cargo is never on the map,** neither for its buyer nor for raiders. The buyer knows when it arrives.
- The seller is not told that what it sold was captured, and nobody else is told of the raid. Public prices do not change by it.

The non-interference test gives a rival fleets that blockade the ports of another and take its cargo, out of sight of the player. `TestPlantedLeaksAreFound` shows the blockades of others, and sends a message that tells how many raids there were.

### What war, peace and a transfer show

- **Wars are public,** like reputation: every nation is told the two nations, who declared, since which tick and whether there was a cause. So a declaration tells its target that it is one, and everybody else too.
- A declaration tells the two that their treaties and proposals are gone, and closes their trade. Others learn only what they see of the reputation and relations.
- **Peace** shows that the war is over. Nobody outside the treaty learns its other terms.
- **Truces and causes** are told only to the nation itself. Its causes follow only from what it knows: what was done to it, and the owners of provinces as it last saw them. So the list tells nothing new about the map, and a refused declaration only says what the player knows already.
- **Occupations** are listed for the owner and the occupier alone, each with the tick of the transfer. So an owner learns who holds its town and since when, also if it does not see the town, and an occupier learns that its occupation has ended.
- **A transfer** changes the owner of a province. Others learn that as they learn any new owner: when they see the province.
- An attack on a unit of a nation at peace is refused as not possible, because the player sees whose it is. A unit out of sight, a missing one and one's own give the same answer as before.

### What minor nations tell

A [minor nation](gameplay.md#minor-nations) is a nation like any other for the fog of war. Its garrison, stock and money are as hidden as those of a player. No view lists one that the player has not met, except those that [lost their player](#what-an-elimination-shows), because everybody knew them. Relations, partners, offers and wars with it are left out until then, and naming it gives the answer for a missing nation.

- **Favour:** a player is told its own favour, what the last hour changed it by, and its own subsidy. It never learns the favour, the subsidy or the name of others.
- **Ahead, equal or behind** compares its favour with the best one of all others. That tells whether somebody courts the nation more, and with one's own favour a limit on how much. Whoever changes its own favour on purpose can narrow it down. We accept that, because without it nobody could tell why a minor nation waits. It does not tell who or how many the others are, nor whether they are fit to be joined.
- **A minor nation that does not join** a fit nation with 100 and the lead is in a war, which is public, or has an occupied province.
- **Joining:** the new owner is told so. Those that had favour or paid a subsidy learn that it joined another nation, and not which. For all others it is just gone, as after a conquest. Who has the land shows as after any other transfer. The [scores](#what-the-scores-show) can give a hint of who it was, hours later.
- **Offers** tell what a minor nation has to sell. They follow from the terrain and the visible deposits of its whole land, so a player who knows a corner of it learns something of the rest. Hidden deposits never count, even if somebody has found them. A smaller offer tells that others have bought, or that a province is occupied. What it asks for tells how much money it has, up to its limit.
- **Public prices** count its trades like all others. A cheaper good can thus tell that some other nation has met a minor one that sells it.

The non-interference test lets a rival court all minor nations in both matches, so that the player is behind. In one match a second rival courts them as well. Garrisons, stocks of goods that are never offered and hidden deposits of minor nations differ too. `TestPlantedLeaksAreFound` shows the favour for others.

### What war points and a peace conference show

**War points** are told only to the two nations of a war, as two sums. They count units destroyed and towns that fell, which both know of. They follow from the public price of a unit, never from its strength or from damage. Little remains:

- A nation that struck a unit learns that it fell, and not that it withdrew from sight or went aboard.
- A nation that destroys a unit and gets no points learns that the owner did not see who struck. The owner gets no hint, since the points of its enemy do not change.
- Whether others struck the same unit shows to nobody: each gets all points.
- After a transfer the points of a town stay, so the old owner does not learn when the new one loses the province to somebody else.

**A conference** is told to the nation that it is on and to those at war with that nation. Nobody else learns of it. The transfers and the peace that follow are public like any other.

- **Demands** can name only provinces that the nation knows as the enemy's. Any other gives `INVALID_TARGET`, whether it does not exist, is not known or has another owner.
- **What participants see** of who would get what takes every province as the enemy's, and not as its last. So it does not tell who owns a province now. The enemy sees what would really happen. The revision goes to the enemy alone, because it also changes with what only the enemy knows.
- **Who demands, tells something of itself:** the others learn the name of the province, also if they have never seen it, and from half the cost that the nation occupies it now or had it at the start. The order in which a province is given shows whose balance is higher, and a demand that no longer fits shows that its balance fell. All of this is about provinces that the nation chose to name, and the conference needs it to be fair.
- **A refusal** shows to all enemies of the nation as a later time at which a conference can be opened, also to one that declares war afterwards.
- **After the settlement** a participant that did not get a province learns that it was no longer the enemy's, was its last one or no longer fitted.
- **A nation that cannot pay** is told so alone. The others see a conference that is still open.

The non-interference test gives rivals points and a conference in a war that both matches have.

### What pacts, notices and calls show

A pact, a notice and a call are told only to the two nations concerned. The war that follows is public. The target of a declaration learns of it as soon as the notice is given, and everybody else when the war starts.

- **The declarer** gets the same answer whether the target has partners or not. It learns that the target has some when they join.
- **The caller** is not told whether a call binds, because that would tell of a pact with the enemy. When a call is gone, it can still conclude something. If their pact ended, the partner refused. If the pact goes on and the caller had a cause, the partner either joins with a notice or has a pact with the enemy too. A partner that is not called has a truce or a war with the enemy, which the war list may show, or has lost the game.
- **The enemy** learns nothing of a call. A notice does not say whether it was given for a partner. Since most who declare war start at once, a notice says no more than what the pact between the two did.
- **Who broke a pact** sees until when it still owes notice. The other nation is not told that time.
- **An answer** to a call that is not there gives `INVALID_TARGET`, whatever the reason: a nation that does not exist, one that did not call, or a call that has lapsed.
- **The land of an ally** counts as the nation last saw it. The nation sees it with the eyes of the ally, also a town that is occupied. A province that passes to another nation takes that sight away in the same tick. If nobody else shows the loss, units still draw supply, rest and flee there as if there were none, so nothing tells of it. The ally's coast supplies and repairs ships whether or not it has a port, because the nation may not know that.
- **What others can see:** units that stay supplied far from home, rally or flee to the town of another nation, or slow a siege hint at an alliance of their owner. This follows from units and towns that the player sees, and we accept it.

The non-interference test gives rivals pacts, notices and calls, also a call against the player.

### What a vassalage shows

Who is whose vassal, since when, and when an annexation becomes possible is told to everybody, like the wars. So is who was annexed by whom. Minor nations have no part in it, so no name in it is one that a player may not know.

- **The tribute** is a term of the treaty, which only the two have. The overlord learns from what it gets how much its vassal takes in taxes. This is part of the bargain.
- **A proposal** of either kind is told only to the two. It is refused for what the sender can know: the public vassalages, the time as a vassal, the wars that it sees, and what is so in its own nation. An unknown minor enemy of the vassal is not counted for the proposer.
- **What only the other nation knows** stays hidden: a loan from a third nation, an occupied province or that it has no land. The proposal stays open, and only the one that tries to accept is told that it cannot.
- **`ReleaseVassal`** gives `INVALID_TARGET` for any nation that is not a vassal of the sender, whether or not it exists.
- **The debt** of a vassal is not shown to its overlord. The client warns of it before the overlord signs.
- **After an annexation** the heir sees with the units and provinces that it got. The player of the nation that is no more [sees nothing any more](#what-an-elimination-shows). Its partners see that their treaties are gone, and everybody is told why.

The non-interference test gives others a tribute and open proposals of both kinds. `TestPlantedLeaksAreFound` shows the tributes of others.

### What a Congress shows

The [Congress](gameplay.md#congress) is public: its dates, all proposals, what is voted on, how many votes each nation has, the last result and what is in force. The votes are the reputations, which are public anyway. Only nations with a seat have a part in it, so no name in it is one that a player may not know.

- **A vote is secret until the result.** Until then the view has only the nation's own vote, and what its own silence would mean, which follows from its own relations. Nothing says how many have voted. A changed vote changes no view but its own.
- **The result names each nation's side and votes, but not whether it voted or stayed silent.** The side of a silent nation shows which of two nations it likes better, no more. Nobody can tell this from a vote, but may guess. We accept that, and a player who does not want it can vote.
- **A claim** tells everybody the province and who holds it, as the claimant knows it. The claimant chooses to publish this, and the client says so. The nations are public; that one of them holds the province may be news to others.
- **The provinces that a nation can claim** come from what it knows: a province that has changed hands unseen is offered with the holder that the nation last saw. Only that nation gets the list.
- **Refusals:** a province that is unknown, does not exist, is held by a minor nation or to which the nation has no claim gives `INVALID_TARGET`, and so does any nation that has no seat in the game. All other refusals follow from what is public.

The non-interference test gives others secret votes in a Congress. `TestPlantedLeaksAreFound` shows one of them.

### What the scores show

The [score](gameplay.md#score) of a nation follows from its army, its treasury and its stocks, which are secret, and from those of the leader. So the exact scores do not leave the server as long as the match goes on. [Afterwards](#what-the-results-show) they do. Everybody in the match gets the same scoreboard:

- **One of five words** for each of the three categories of each nation, and the tick that they are from. No number, no total, and the nations in the order of their keys, so that nothing says who is ahead within a word.
- **Six hours old.** The state keeps the words of the last hours and only hands out the newest that is old enough. It keeps no exact score there. What a nation does now shows nowhere before.
- **The own nation like any other.** A player knows its own army. Its exact share would tell it that of the leader, and at once if it were not old.
- **A nation that has lost** is left out, also of samples from before. That it has lost is public anyway.
- **In the first hours** there is no scoreboard, and a match from before there were scores starts with none.

**What others can conclude**, and we accept:

- Roughly who was strong or rich six hours ago. That is what the scoreboard is for.
- A player who knows its own values can work out a range for the largest one. If its army is all that it has in the military category, for example, and it is weak there, then the largest army, for each province that its nation had at the start, was between about 1 and 2 times its own. Everybody knows how many those were. It does not learn whose that is. Every category mixes several measures with other leaders, so the range is wider in most cases. An [embassy](#what-an-embassy-shows) tells more, and says of whom.
- A [minor nation that joins](#what-minor-nations-tell) somebody counts for the diplomacy score. While few nations have a vassal, an annexed nation or a joined one, the first can lift its word at once. So whoever lost a minor nation to another suitor, or notices that one is gone, can guess six hours later from a word that rises who has it, and a word that falls can mean that the leader now has more of them. No name and no number is told, and the transferred land shows its owner to all who see it anyway.
- A word that changes says that something crossed a limit in one hour, six hours ago. It can be the nation itself, or the leader that it is compared with. A player who changes its own army on purpose to find a limit gets one answer an hour, about a state that is long gone.

The non-interference test runs its pairs for less than six hours, so they must show no scoreboard at all. Further pairs go on for longer. A hidden army or treasury changes nothing in the view for six hours, then only the scoreboard, and nothing at all if every nation stays in its band. So does a pair in which a minor nation that the player does not know joins a rival (`TestJoinedMinorNationShowsOnlyInOldBands`). Planted leaks are the words of this moment, the exact scores of others, the exact score of the player, its own words without the delay, and who leads.

### What a season ranking shows

A match without an end publishes the [places](gameplay.md#seasons) of the nations every 30 days. They follow from the exact scores, so:

- **Only the order leaves the server.** The state keeps no score with it, so no mistake can send one.
- **Six hours late.** The order is worked out when the season ends and waits in `victory.Board`, which hands it out only once it is old enough. Until then the views are the same as if there was none. The oldest season also goes only when the new one shows.
- **The same for everybody**, in the scoreboard.
- **A nation that has lost** is left out, and its place stays empty. The gap tells the place that it had. It is out of the match, and that it has lost is public.

**What others can conclude**, and we accept:

- Who was ahead of whom in total, once a month and about six hours before. The words never tell that. Together with them it can narrow the categories down: of two nations with the same three words, the one ahead has more points in at least one category, or won a tie. It does not tell in which, nor by how much.
- That the leader is a worthwhile target. That is the price of having a ranking.
- A player knows most of what its own score is made of, but not what the best nation has, by which it is measured. So its own place tells roughly how it compares, and no number of anybody.
- Everybody knows when a season ends, so a nation can prepare for that moment, for example by hoarding or by signing treaties. The final score of a timed match has the same weakness.

`TestSeasonsShowNothingEarly` runs pairs of matches over the end of a season, in which a rival gets a hidden army and treasury right before it. The views are identical for six hours. After that only the scoreboard differs. Among the planted leaks are the ranking before its time and the exact totals in it.

### What the results show

Once a match is over, its secrets can no longer help anybody in it. Everybody who has a seat, also a player who lost early or joined late but not one who left, gets the [results](gameplay.md#results): the exact scores, how each nation lost, public events, and the total of each nation after each day. They contain no map, no stocks, no units and no treaties, and an event is only what everybody was told when it happened.

**Before the end nobody gets any of it**, and nothing tells that it is there:

- **The daily totals are kept in the state while the match runs**, because they cannot be worked out later. They are exact, so they are not on the scoreboard, whose words are made to be shown, but in the `victory.Archive`. `state` never hands the archive to `sim/vision`, so no view can hold it. The adopted resolutions beside them are public anyway.
- **Nothing goes to the database before the end.** The rows of the results are written in the same statement that makes the match `finished`.
- **One answer for all.** `GET /api/matches/{id}/results` answers 409 `no_results` for every match that is not over, whatever happens in it, and does not look for results at all then. Whoever has no seat gets the same 404 as for a match that does not exist, also while a public match is still in the lobby.
- **The end is told once it is certain.** Players hear who has won only after the last snapshot is saved. Otherwise a crash could run the last ticks again, with other commands, and somebody else would win.

Somebody in two matches learns nothing about the one that goes on, because each has scores of its own. The non-interference test has the daily totals among its planted leaks, and another test runs a match over the end of a day and checks that no view changes with them.

### What an alliance shows

While an alliance holds, each of the two is shown the hexes that the other sees by its own eyes. A hex that is shown is like any other visible hex, so all rules above for units, owners and occupiers in sight apply. Nothing in a view says who shows a hex. The tests of each row below are listed in `sidechannels_test.go` too, and a row without one fails.

| Side channel | What an alliance changes |
| --- | --- |
| IDs | Nothing. Each nation has its own secret IDs, so allies cannot match them. A unit that leaves the joint sight gets a new one when it returns |
| Following units through fog, attack orders | Units can be followed as far as the joint sight reaches. When the alliance ends, what only the ally saw is lost like any other target |
| Errors | `INVALID_TARGET` for a unit that only a former ally sees, as for any other out of sight |
| Paths, reactions, retreat, standing orders | They follow the joint sight, because it is what the nation sees |
| Reach of supply, known owners, causes for war | They follow what the nation saw, also through the ally, and later what it remembers of that |
| Orders, stance, route, morale, supply and exact strength of an ally's units, and who is aboard | Nothing. They are sent only to the owner |
| Whom units strike, and how a unit went | Nothing. Both are sent only to the owner of the unit, see [above](#who-strikes-whom) |
| Economy, deposits, surveys, unrest, research, offers, tariffs | Nothing |
| Spies | Nothing. An ally is never shown what a spy shows, because that would tell where the spy is |
| Sieges | An ally sees who occupies a town, but gets no progress of a siege in which it has no part |
| Embassy figures | They stay rounded, but an ally can count exactly, see below |
| Message size | A view grows with the joint sight, so it depends only on what the player may see |

What a player can work out, and what we accept:

- **An ally sees where all units on the map, towns and provinces of the other are,** and how far they see. So it can count them, sees each recruit appear, and learns at once of each province that is won or lost. This is what an alliance is for. Who does not want it signs a defensive pact.
- A unit of an ally cannot leave the joint sight. So one that vanishes has fallen, was disbanded or went aboard a ship, and is not merely out of view.
- The ally's spies and other allies stay secret, but an ally that marches against something that the joint sight does not show probably knows of it from them, or from memory.
- **Others** are not told who is allied. A nation whose units go after what only another one can see, or find their way through land that they have not explored themselves, probably has an ally there.
- **A former ally** keeps what it has seen: land and the last state of what was there. Towns stay where they are. Units can move, and it is not told.
- A team can pass on by talking all that its members see, also from spies, along a chain of allies and after a break. The game cannot stop that, and does not count as a leak what players tell each other. What it shares by itself always ends with the alliance.

**The end is immediate.** Sharing stops with the tick in which the alliance ends, for whatever reason. The last thing seen is the state at the end of the tick before, and nothing that the former ally first saw in the tick of the end is shown. Deltas and views after a reconnect are made from the same sight, so neither says more.

In about half of its pairs, the non-interference test gives the player an ally in both matches. Most of these alliances end during the run, and from that same tick on units of the former ally and others appear, vanish and walk where only it sees them. In the others the ally has explored more, has a spy and has another ally, which the player must not notice. Secret alliances of others leave out nations whose units march near the player, because their way may hint at it, as said above.

### What standing orders show

Reserves, rules and their outcomes are sent only to their nation. Nobody else learns that a rule exists. An outcome says nothing that the nation does not see in its own part of the view. A command about a rule or province that is not the player's own, or does not exist, gives `INVALID_TARGET`.

Most rules act on the minute, in the economy tick. Training and building show to others no more than any spending, such as in the [figures of an embassy](#what-an-embassy-shows).

The offer of a rule looks to others like any other: it has the same fields and the same kind of ID, and nothing says that a rule posted it. Only the nation itself gets the number of the offer with its rule. The timing can still show something:

- An offer that appears or vanishes exactly on the whole minute, again and again with the same price, is probably that of a rule, though a command can land there too.
- Such an offer tells that the stock of its owner is under or over some level, and one that vanishes without a trade that it no longer is. The level itself is not told. A new offer comes 10 minutes after that at the earliest.
- An offer that comes back in the minute after it was filled tells that its owner wants more.

Rules about units use only what their nation sees or last saw. A border is one to a province that the nation knows a stranger to hold, and an army that falls back avoids only enemies in sight. If an ally has lost a town unseen, the army goes there all the same, so neither the way nor the outcome tells anything hidden. Others can conclude from what they see:

- An army that leaves a battle as soon as its strength has fallen to a round percentage, time after time, probably has a rule to fall back. Who has found out the percentage can use it to drive the army off, and where it goes hints at the nearest town that its owner holds to be safe.
- A new unit of the same type in the same town after each one that marched off hints at a rule that recruits.
- A treaty that is signed, or a call that is answered, on the first whole minute after it was made hints at a rule, though a command can land there too. Whoever proposes again and again can find out roughly from which relation on, and with which terms, a nation accepts or declines by itself. Whoever tries that can be answered by hand, or by a rule for one nation only.
- Whoever proposes learns only whether the proposal is signed, gone or still open. A proposal that a rule declines looks like one that the player declined. One that stays open may be left for the player, fit no rule, or be one that the other side cannot sign. No reason is ever sent. In the same way a caller sees only the war, the notice, or the call that is gone.
- A stance is never sent to others. Units that go after enemies by themselves show it, whether or not a rule set it.

None of this tells whether the owner is connected, because rules run all the same. Who does not want to show it can post offers by hand.

**A preview** is free and can be repeated, so it must not tell more than putting the rule and letting it run would.

- It runs on a copy that holds the whole state, on the server. Only the outcomes, effects and costs of the player's own rules leave it, in fields made for that. Errors are logged and never sent.
- Rules use only what their nation sees or remembers, so the preview does too. Only the player's own rules run on the copy. What other nations would do at the same time plays no part in it, and nothing hints that they have rules.
- A draft gets the same refusals as the command `PutRule`: a province that is foreign and one that does not exist are both `INVALID_TARGET`.
- **What remains:** a player can learn without any cost whether an open proposal could be signed now, and what the treasury would be left with. Accepting it by hand tells the same, but then it is signed. A way back can be asked about before a rule for it exists. It uses only what the nation knows, like any order to move.
- `BUSY` can come from the previews of others, so it hints at how busy the server is. It names nobody.

The non-interference test gives a rival reserves and rules of every kind that the player must not notice. One of them signs an embassy with another rival. The rule about calls only leaves them, because wars and reputations are public. Those that trade post nothing there, because everyone sees offers, and those about units are for places far from all that the player sees. `TestOfferOfARuleLooksLikeAnyOther` compares an offer of a rule with one of a player. In every 20th pair the player also asks for previews with drafts of several kinds, and the answers must be the same in both matches.

### What the report of the time away shows

Each player nation has a journal, from which the ["while you were away" report](gameplay.md#while-you-were-away) is made.

- **Only `sim/vision` writes it**, by comparing each part of the view of the nation with the one before. What the view hides cannot be in it. Other packages hand over only what the nation itself did or lost: acts of its rules, its trades, and which of its units it disbanded.
- **It never learns later.** An entry keeps what was known in its tick. A nation or place that was unknown stays out, even if it is discovered the next minute.
- **It does not depend on anybody being connected**, and is kept for the nations of bots too. So the report of nobody differs because somebody is away.
- **The last visit** of a player is in the database with the seat, not in the simulation. Only the report of that player and the [caretaker](#what-a-caretaker-shows) use it. No answer of the server tells it to others.

The journal is one of the deliveries that the non-interference test compares, and one of the planted leaks is in a journal.

### What historical events show

An [event](gameplay.md#historical-events) happens when its conditions hold, and the content is public. So whoever hears of one learns that they held. `events.Happened` decides who hears of it, by the same rule for all events:

- **The nation that is asked**, the first actor, always knows of its events, sees the question and its own answer, and whether that was the default.
- **Any other actor** hears of it only if both hold:
  - **It has changed something that this nation sees anyway:** its own goods or money, its units, or how it stands with another. It is told the tick of that change, not of the event. A loss of nothing, because there was nothing left, is no change.
  - **No condition is a secret to it**, by the table below. One that is hides the event for good, whatever else it changes.
- **A nation that is no actor** hears nothing, and neither does an actor that fails one of the two. It sees the change itself, for example money that came, as it would without this rule.
- **Nobody is told** that another nation is or was asked, what it chose, or that it let the time pass. An actor can conclude the choice from what the event did to it, because the choices are public.

| Condition | An actor that is not asked may learn that it held |
| --- | --- |
| `reputation_at_least` | Yes. Reputations are public |
| `owns_province` | Yes. Who has which land at the start is public, and the change that the actor sees tells the rest |
| `relation_at_least` | Only one of the two nations |
| `stock_at_least`, `treasury_at_least` | Only the nation itself |
| `event_happened` | Only who knows of the other event. That one has not happened is never told |
| Any other | No, until somebody decides it in `mayKnow` |

**What this costs:** some actors never hear of an event that touches them, because it depends on a secret of another. `TestActorsThatNeverHear` lists them, so the author of an event sees it. England hears nothing of the Seven Years' War, for example, because it depends on how France and Austria stand.

**What others can conclude**, and we accept: `owns_province` tells an actor that the first one still holds a certain province in that year, or does not. It learns this once, only of a province that the public content names, and only when the event reaches it.

The journal and the alerts come from the view, so they tell no more. The [encyclopedia](world-and-history.md#encyclopedia) has every event, but is the same for everybody and knows no match.

### What an alert shows

An [email](gameplay.md#alerts) leaves the game and stays in an inbox, where others may read it.

- **It comes from the journal** of the nation, like the report of the time away. `match.News` turns that into numbers by kind before `notify` gets it, so no mistake there can tell more. A linter rule keeps the world, the state and the views out of `notify`.
- **It has no names:** none of a nation or a place, because they would tell how the player stands, and none of a player or a match, because people choose those and could write to a stranger that way.
- **When it comes** depends only on that journal, the choices of the player and the clock. An attacker who is not seen makes no entry, and so no email. That none comes tells nothing either: the game would not show it.
- **Nobody else learns** whether a player has alerts, gets them or is away. No answer, message or error tells it. Metrics count, and name nobody.
- **A notification of the browser** comes from the views that the tab has, so it cannot tell more.

### What a caretaker shows

After 72 hours without its player a nation gets a [caretaker](gameplay.md#the-caretaker). Whoever learns that can attack without an answer, so nobody is told.

- **No message, list or answer changes:** the seat stays that of the player in the lobby, in the match and in the database. The server tells only the player, in the report. An attempt of the server to give a caretaker's command after the player is back is dropped and shows nowhere.
- **Metrics and logs** name neither match nor nation. The number of running bots counts caretakers among all others, and only operators see it. A command has the source `bot` in the log, for a seat of a person. Only operators can read that, and they can read the last visit too.
- **What others can conclude:** a nation that answers neither messages nor most proposals, joins no calls, does not grow or research any more, refuses each peace conference within half a minute and offers plain peace may have a caretaker. Offers to sell appear only when it is in debt. A player who does nothing for three days shows much the same before the caretaker comes. We accept that.
- **What it gives nobody:** it pays nothing, sells only on the open market, and signs only peace and pacts of non-aggression. So a second account gains nothing by being left alone.

### The key test: non-interference

Take two worlds that are identical in everything nation A can know and different elsewhere: extra enemy armies, other deposits, another treasury. Run both and compare what A receives.

**The bytes must be identical.** This property test runs on random worlds in CI and covers views, command results and notices. It catches leaks nobody listed. Hidden deposits differ everywhere but in the provinces that A surveys.

The test is `TestNonInterference` in `server/internal/sim/state/noninterference_test.go`, with 500 pairs. A task that adds state also adds a change to `hiddenChanges` there, and one that adds a kind of message adds it to `deliver`. `TestPlantedLeaksAreFound` proves that the test notices mistakes. Nothing makes notices during a match yet, so they are not covered.

The [hostile client](../../tests/load/README.md#hostile-client) does the same with a player who sends forged commands all the time, and with a whole server between two matches and the player.

## Bots

The server's own computer players are held to the rules of a player, see [Bots](architecture.md#bots).

- A brain gets only what `sim/vision` built for its nation, the same messages as a client, and the public game data. Its imports are limited, so it cannot reach the world or the state.
- It can only give the commands of the protocol. They are checked, limited, logged and run like a player's, with the same resources.
- A bot opens no socket and changes nothing that other players receive, so during a match they learn no more about who is a bot than before.
- Metrics about bots name neither match nor nation, and nothing logs what a bot sees.
- A bot plays for a person only if that person has been away for long. The match itself checks that for each command, at the moment in which it accepts it, and refuses all from the moment in which the player is back.

## Resource integrity

- One ledger function changes stock and money. It takes a source, a destination, an amount and a reason.
- A reason is a source, a sink or a transfer. The ledger refuses a move that does not fit its reason, and a refused move changes nothing.
- Goods only appear from named sources (production, deposits) and vanish into named sinks (consumption, loss).
- After every economy tick: total before + sources - sinks = total after. A mismatch pauses the match and alerts staff, see [the audit](architecture.md#ledger-audit).
- Nothing may go below zero except the treasury, down to the credit limit.
- Any match can be replayed from its log. A state hash is recorded every minute, and one that differs shows tampering or a bug. `cmd/replay` does this and finds the minute of the first difference and the commands that can be the cause, see [verification](architecture.md#match-lifecycle-and-persistence).

## Detection

Prevention is absolute where possible. The rest produces signals for review.

| Signal | Suggests |
| --- | --- |
| Actions repeatedly aimed at hidden targets | Leak or probing |
| Constant reaction times, no rest for days | Unlicensed bot |
| One-sided trades between related accounts | Feeding |
| Shared device, network or payment method | Multiple accounts; weak alone, since families share networks |
| Many malformed messages | Modified client |

`internal/anticheat` records them as rows in `cheat_signals`. Its numbers are constants in `anticheat/rules.go`, like the [rate limits](architecture.md#rate-limits), and the hours are hours of the match.

| Kind, weight | Raised by | Where it is noticed | Why the nearest honest play does not |
| --- | --- | --- | --- |
| `hidden_targets`, 20 | 30 commands from the browser within an hour that got `INVALID_TARGET` | The gateway, when it sends the result | A player gets it now and then, for a unit that has just gone out of sight |
| `constant_pace`, 40 | 80% of the last 200 pauses between commands are within 10% of the middle one. Pauses under 2 seconds or over 10 minutes do not count | The command log, once an hour | People pause for 2 seconds and then for 20 |
| `no_rest`, 40 | 3 days without a break of 3 hours | The command log, once an hour | People sleep |
| `one_sided_trades`, 30 | 5 trades within a day between two players in which the seller got twice the market price or more, or half of it or less, if they gave one side 500 ducats more than the other, and that is at least 80% of what they gave both | The match, after each economy tick | The price is public, and a bad bargain is rare or goes both ways |
| `malformed_messages`, 30 | 5 sockets within an hour that closed over malformed input. They keep the seat out for a while too | The gateway | The game's own client sends none. A message that takes too long is not counted, because a bad network does that |

- **What is not recorded:** nothing yet notices a shared device, network or payment method. The server has no data for it, and what it may collect has to be decided first ([#106](https://github.com/dobizz/imperyalismo/issues/106)). So `one_sided_trades` cannot tell either whether two accounts are related. It looks at all pairs of players in a match, and whoever reviews it judges that.
- **Hidden or missing:** the server does not tell the two apart, and a signal does not say which it was. The command log and a replay do.
- **Reaction times:** the server cannot know what a player reacts to. The pace of the commands is the nearest that it has. A script with random pauses passes, but not without rest.
- **Market price:** what the market says a unit is worth in a [liquidation](gameplay.md#solvency), before anybody trades it in that tick. The tariff does not count as money for the seller. Gifts by treaty are no trades, so they raise nothing.
- **Who is meant:** the account that sent the message, or that had the seat at the trade. A trade gives a signal to each of the two. What bots and caretakers do in a seat raises nothing. Agents are the permitted route, so they may be steady and tireless, and what they do raises only one signal: aiming at hidden targets may mean probing by an agent too, so its orders and its dry runs are reported like the commands of a browser.
- **Tutorials** raise nothing. A player alone with a bot in a match that counts for nothing can gain nothing, and a beginner may well try odd things.
- **The evidence** has counts, ticks and seat numbers, and never a name, an account or an address. The log of the match has the rest for as long as it is kept.
- **Once a day:** the same kind about the same player in the same match, and for trades the same partner, is stored at most once in 24 hours.
- **What it costs:** noticing something takes a look at a few numbers in memory. One write every 10 seconds at most brings all new signals to the database. The look at the command log takes about 0.2 seconds for each match once an hour, with a million commands in the log. Nobody waits for any of it.
- **What gets lost:** a restart forgets what was counted in memory and not yet a signal. If the database is gone, 1,000 signals wait and the rest is dropped, which the server's log says without naming anybody.
- **Bots:** `make bot-signals` lets 16 bots play two whole matches of 7 days as if each were a person at a browser. In the two matches together 1 of 32 raised `constant_pace` and 1 of 32 `no_rest`, which look for programs, as bots are. Nobody raised another one in 14,273 commands and 4,972 trades between seats. The test allows 2 of 16 for each of these two and none for the others, and the usual tests play an hour. Bots have no socket, so `malformed_messages` is checked only by there being no command that is malformed.

**Signals are for operators only.** No view, answer, error or download of the own data tells that there are any, and only `cmd/gameserver` may import `internal/anticheat`, which a linter checks. They have no effect on a match. A signal comes from a match that may still go on: how much two players traded, or that somebody aims at what they cannot see, is hidden from the others. So a moderator with a seat in the match must not see it, see [the seat check](#the-seat-check).

Signals never ban automatically. They build a case in `cheat_signals`. A person reviews it with the replay, acts, and the player can appeal, see [moderation](#moderation).

One account may hold one seat per match. Trades far from the market price are flagged. Allied feeding is to be limited by a gift cap, which does not exist yet ([#107](https://github.com/dobizz/imperyalismo/issues/107)). Trade at an agreed price creates no money: the one thing that does, a technology that adds to tariffs, is limited by what the nation earns without trade.

## Moderation

Players report each other, and moderators look at reports and signals, issue sanctions and decide about appeals. The addresses are in [architecture.md](architecture.md#moderation-api), the tables in [database.md](database.md#trust-and-safety), and what a person does in the [runbook](../runbooks/moderation.md).

### Who is a moderator

- `users.role` is `player`, `moderator` or `admin`. Only an operator changes it, with `cmd/admin role`, which writes an audit event. Keycloak knows nothing about it.
- The server reads the role with the session at every request, and the store reads it again in the transaction of every call. So losing the role works at once.
- Whoever is not a moderator gets the same 404 for everything under `/api/admin/`, whether or not there is something.
- Nobody sees their own case. Only an admin sees the case of a moderator or an admin.

### The seat check

**A moderator learns nothing about a match that goes on and in which they have a seat.** Two conditions in `store/moderation.go`, `mayReview` and `mayShow`, decide this for all routes alike. Every call about an account goes through `onCase`, which uses the first one.

- **An own match** is one in which the moderator has a seat, had one or has lost, until it is `finished` or `cancelled`. It counts from the lobby on, because what somebody learns there is still of use later.
- **Everybody else in an own match is out of reach altogether,** and not only the match. Even a suspension tells that a nation has nobody, and a signal how much somebody trades. The case, its evidence and every decision answer 404, which is the same answer as for an account that does not exist. Lists, their counts and the search leave the account out.
- **A report from the lobby** can be about somebody who has left before the start. The account can then be reviewed, but nothing in the case shows that match.
- **Joining after looking** is refused: opening a case writes the unfinished matches of the account, and those that its reports and signals name, to `match_inspections`, and the moderator can never join these (409 `inspected_match`), also after losing the role. A lock on the row of the moderator puts opening and joining in an order.
- **No state is shown.** A case never contains anything from the world of a match: only counts of commands, their first and last tick and time, the number of state hashes, and chat. There is no viewer of a live match. Whoever needs more replays the match with `cmd/replay`, which only an operator can.
- `TestModeratorWithASeatCannotOpenTheMatch` in `httpapi` tries every route in every such situation, and compares the answers with those for a missing account. A new route has to be added to it, or it fails.

### Reports

- A player with a seat in a match reports the person in another seat, from the list of players, which the results link to. Bots cannot be reported.
- The reasons are `cheating`, `abuse`, `name` and `other`, with up to 2,000 characters of text, which is cleaned like the chat.
- At most one report about the same player in the same match in 24 hours, and 10 in all.
- **The reporter learns only that the report was received.** The limits follow from their own acts alone, and stay the same whatever became of an earlier report.
- The message has the name that the reporter saw, because a seat can pass to somebody else. If it has, nothing is stored (`seat_changed`).

### What a case shows

Reports, signals, sanctions with appeals, and the audit events about the account. For each match that a report or a signal names, a moderator can ask for the evidence: the numbers above, what the player wrote to everybody, and what they wrote privately to those who reported them in that match. Other private messages stay private, and the case says nothing of their number.

### Sanctions

| Kind | Length | Effect |
| --- | --- | --- |
| `warning` | None | The player is told |
| `unranked` | 1 to 365 days, or until lifted | No rank in the results of matches that end while it is in force. The others keep their places, so there is a gap. Lifting it brings the rank back |
| `chat_mute` | 1 to 365 days, or until lifted | Every chat message is refused (`FORBIDDEN`), which only the sender learns |
| `suspension` | 1 to 365 days | The player cannot play |
| `ban` | Until lifted | The player cannot play |

- **The server enforces them** when it stores a chat message, reads results, or checks a session, a login, a ticket, a socket or a change of a match. A socket that is open closes within 5 seconds.
- **They end by themselves,** because the time is compared at each use. No job has to run.
- **A suspended or banned player can still sign in,** but only to read the decisions, appeal, [see and cancel what they pay for](monetization.md#the-store) and sign out. They have to ask for their data or the deletion of the account by another way until then.
- **A sanction never changes a match.** The seat stays, and a [caretaker](architecture.md#the-caretaker) comes after 72 hours as for everybody who is away. Nobody is told.
- **The player is told** the kind, the reason, the dates and what became of the appeal, but not who decided. The home page shows what is in force, a warning for 30 days, and the account page shows all. The reason must not mention signals, reports or other players, which the form says.
- **A suspended or banned player gets no [alerts](gameplay.md#alerts) by email.** The choices stay.
- **`unranked` can be seen** by those who played in the match, as "Not ranked" without a reason.
- Payments and entitlements are not touched. So a subscription goes on and renews until the player cancels it, which they can always do. They cannot buy anything.

### Appeals

- A player can appeal once against each sanction while it is in force, with up to 2,000 characters.
- Somebody else than the moderator who issued the sanction decides. A server with one moderator needs a second person for that.
- Granting an appeal lifts the sanction, and lifting a sanction grants an open appeal. A rejection is final. The player learns the result without a text.

### The audit trail

Everything a moderator does through these tools is an event in `audit_events`, also looking: the list, a search, a case, evidence, and every decision. The event is written in the same transaction, so there is no act without its event. A refused attempt leaves none. A trigger refuses to change, delete or truncate events, except for forgetting an account that is deleted. Events name accounts, matches and rows by ID and never contain a text. A case shows the events about its account, without those that name an own match of the moderator.

Every command of `cmd/admin` that changes something writes an event in the same way:

| Command | `action` | `target` | `details` |
| --- | --- | --- | --- |
| `end` | `match.end` | `none` | `match`, and `tick`, the last one that it is known to have reached. Only for a [suspended](architecture.md#matches-of-other-rules) match |
| `grant` | `entitlement.grant` | The account | `key`, `source`, `starts_at` and `ends_at` of the row in `entitlements`. `ends_at` is null for ever. `item` is null, except for a cosmetic item |
| `resume` | `match.resume` | `none` | `match`, and `tick`, the one that went wrong. What did not add up is secret and stays in `match_pauses` |
| `role` | `role.set` | The account | `role` |

- **They do not say who the operator was.** An operator has no account, so `actor_id` is null. The name of the user or the computer would prove nothing, because whoever can run the command can choose it, and it would be personal data that nobody can delete.
- **`paused` and `suspended` write none,** because they change nothing.
- **What a player buys** is not an admin action. Its record is the sale, in `checkouts`, `purchases` and `subscriptions`.
- `TestEveryChangeIsInTheAuditTrail` in `cmd/admin` runs every command, also without a working audit trail, and compares all tables before and after. A new command has to be added to it, or it fails.

### What moderation does not do

- **The list can hint.** Before opening a case, a moderator sees that somebody has reports or signals and since when, but not in which match, and may still join one. The moderator would have to guess.
- **The absence can hint.** A moderator who knows that a player has an account and does not find it learns that they share a match, which the list of players says anyway.
- **A new account** starts clean. A player who deletes theirs loses warnings and mutes with it. The game does not recognise the person, see [#106](https://github.com/dobizz/imperyalismo/issues/106).
- **Chat goes after 90 days,** also with an open report.

## Limits we accept

Some of what is public in the market follows from hidden things, and a careful observer can draw conclusions:

- When a public offer shrinks and the public volume does not grow, its owner traded with an offer that was not open to everyone.
- A public offer to buy that vanishes was cancelled, filled, or its owner became insolvent, fell into default on a loan, was liquidated or lost the game. The game does not say which.
- Which of two public offers with the same price was filled first can depend on the relation or the tariffs between two other nations.
- The arrival tick of cargo tells roughly how far away the seller's capital is.

A player can share a screen with an ally or run a second account on another network. Technology cannot fully stop this. We reduce its value and handle reports.
