# Hallway test of the tutorial

Checks the "Verify" line of [P8-10](../plan/phase-08-bots.md#p8-10-tutorial-match): a new player finishes without outside help, in a test with five people. An automated test already proves that the tutorial can be finished by doing only what the guide says (`tests/e2e/tutorial.spec.ts`). Only people can show whether they understand it.

**Status:** not done yet. The box of P8-10 stays open until the table below is full and the test has passed.

## Who

Five people who have never seen the game or its code. At least one of them plays few games, at least one uses a phone, and at least one uses only the keyboard, or a screen reader if possible. Write down no names.

## Before each person

1. Start the game with an empty browser profile and an account that has never played.
2. Open the page and sign in, so that the lobby with "New here?" is on the screen.
3. Start a clock when the person takes over. Record the screen if they agree.

## What to say

Read this, and nothing more:

> This is a strategy game that you do not know. Please learn how to play it. Say aloud what you look for and what you expect. I am testing the game and not you. I cannot answer questions until you say that you are finished.

Do not mention the word "tutorial". Whether they find it is part of the test.

## What counts as without outside help

The person reaches the step "You are ready" by themselves. It is **help**, and the test of that person has failed, if anybody explains, points or nods, or if a question is answered with more than "Please do what you think is right".

- Allowed: the guide, the encyclopedia of the game, and everything else on the screen.
- Allowed: skipping a step. Write down which one and why. Two or more skipped steps out of food, trade, sawmill, soldiers and reserve count as not finished.
- Not help: repairing the test itself, such as a lost connection. Stop the clock for it.
- If someone is stuck for 5 minutes on one thing, stop, and write down where.

## What to watch

- Do they start it by themselves, and how long does that take?
- At each step: do they look at the frame, at the text, or at neither? Where do they click first?
- What do they read twice, or misunderstand? Write down their own words.
- On the phone: do they find what is further down in the guide and in the panel?
- Does anybody wait for a building to be ready, although they need not?

## Afterwards

Ask, without looking at the screen:

1. What happens to a nation without food?
2. How do you get something that your land does not give you?
3. How do you notice an attack, and how much time do you have?
4. Why should you not simply take every province that you can?
5. What happens in the game while you sleep?
6. What was the most confusing moment?

A rough answer to the first five is enough. Count the right ones.

## Results

The test has **passed** if all five finish without outside help. Change the tutorial and repeat with five new people if not. The time should be 10 to 15 minutes. If most need more than 20, the guide is too long, even if all finish.

| Person | Date | Device and input | Finished without help | Minutes | Steps skipped | Right answers of 5 | Where they hesitated, in their words |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | | | | | | | |
| 2 | | | | | | | |
| 3 | | | | | | | |
| 4 | | | | | | | |
| 5 | | | | | | | |

**Verdict:**

**Issues filed:**
