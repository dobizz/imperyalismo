/** All that the tutorial says. Names of the content are marked, so that they open their pages. */
import type { Catalogue } from "../economy/catalogue";
import { formatMinutes } from "../technology/time";
import type { Move, Seen, StepId } from "./steps";

export const TITLE = "Tutorial";
/** The button that shows and hides the guide. */
export const GUIDE = "Guide";
export const PLAY = "Play the tutorial";

export const OFFER = {
  title: "New here?",
  text:
    "Learn the game in a short match of your own against a computer player. A guide shows you each step. It takes about " +
    "15 minutes, is free, and counts for nothing. You can stop at any time.",
  later: "Not now",
  running: "Your tutorial goes on. You can come back to it for two days after it has begun.",
  proceed: "Continue the tutorial",
  end: "End the tutorial",
} as const;

export const LEAVE = {
  title: "End the tutorial?",
  text: "This match ends, and nothing of it is kept. You can start a new tutorial at any time.",
} as const;

export const OVER = {
  title: "The tutorial is over",
  text:
    "A tutorial has no results and counts for nothing. You can play it again, or go on to a match with other players " +
    "or with computer players.",
  again: "Play the tutorial again",
} as const;

export interface Names {
  readonly catalogue: Catalogue;
  readonly nationName: (key: string) => string;
}

interface StepWords {
  readonly title: string;
  /** Why it matters, one paragraph each. */
  readonly why: (names: Names, view: Seen) => readonly string[];
  /** What to know once the order is given. */
  readonly after?: (names: Names) => string;
  /** Why it cannot be done now. */
  readonly stuck?: string;
}

/** The name of a good in the middle of a sentence. */
const inText = (name: string) => name.toLowerCase();
const time = (building: string, { catalogue }: Names) => {
  const info = catalogue.info(building);
  return info ? formatMinutes(info.minutes) : "a while";
};

export const STEP_WORDS: Readonly<Record<StepId, StepWords>> = {
  welcome: {
    title: "Welcome",
    why: ({ nationName }, { nation }) => [
      `You lead ${nationName(nation)}, and a computer player leads another nation. This guide shows you how to feed your people, trade, defend yourself and govern.`,
      "The game runs in real time, day and night, also while you are away. So you give orders, and they are carried out over minutes and hours.",
      "The buttons at the top open everything you need. The guide puts a frame around what you need next.",
    ],
  },
  food: {
    title: "Feed your people",
    why: ({ catalogue }) => [
      `Your people eat every minute. Without food they work less, riot and die. One more farm gives you more ${inText(catalogue.good("grain"))} and lets your people grow in number.`,
    ],
    after: (names) =>
      `Done: the order is in the queue. It takes ${time("grain_farm", names)}, and you do not have to wait for it.`,
    stuck:
      "No province of yours has a free place for a farm now. That is fine: skip this step, and look at it again later.",
  },
  trade: {
    title: "Buy on the world market",
    why: ({ catalogue }) => [
      `No nation has everything. What you lack, you buy from others, and what you have too much of, you sell. You need ${inText(catalogue.good("timber"))} for almost every building.`,
      "An offer to buy names the most that you pay. The money is set aside until somebody sells.",
    ],
    after: () =>
      "Done: your offer is on the market. When a nation sells at your price, the goods travel to you. The page “Your offers” shows it.",
    stuck:
      "Your nation has debts, so it cannot offer to buy now. Wait until taxes have paid them, or skip this step.",
  },
  sawmill: {
    title: "Prepare your defence",
    why: ({ catalogue }) => [
      `Soldiers need equipment. For your first ones you need ${inText(catalogue.good("lumber"))}, which a sawmill makes from ${inText(catalogue.good("timber"))}. So a defence begins with the economy.`,
    ],
    after: (names) =>
      `Done: the sawmill is in the queue, and takes ${time("sawmill", names)} once its turn comes. You can order the soldiers already.`,
    stuck:
      "No province of yours has a free place for a sawmill now. Skip this step, and look at it again later.",
  },
  soldiers: {
    title: "Train soldiers",
    why: () => [
      "A town with soldiers in it holds out much longer. An order can also wait: if something is missing, the queue says what, and the training begins when it is there.",
    ],
    after: () =>
      "Done: your soldiers are on their way. They appear in the town, and the list in the panel says what they wait for.",
    stuck: "Your nation can train no soldiers now. Skip this step, and look at it again later.",
  },
  attack: {
    title: "What an attack looks like",
    why: () => [
      "Nobody can attack you without declaring war, and you are told at once. The page “Account” can also send you alerts while you are away.",
      "Then enemies march to a town and besiege it. That takes hours, and longest for your capital. A message at the top right shows it, and a click on it shows the place on the map.",
      "What helps: soldiers in the town, a fort, and allies. Click a unit of yours on the map to give it orders. In this short match you may never see an attack.",
    ],
  },
  governance: {
    title: "Do not grow too fast",
    why: () => [
      "Each province adds to the load of your government. While the load is within the capacity, all is well. Beyond it, less tax comes in, your army costs more and people become restless. A province with too much unrest rebels.",
      "So look here before you take more land.",
    ],
    stuck: "The numbers are not here yet.",
  },
  reserve: {
    title: "Rule while you sleep",
    why: ({ catalogue }) => [
      `Standing orders are rules that work while you are away: they can build, buy and sell for you. First you say what they must never touch. Keep some ${inText(catalogue.good("grain"))}, so that no rule sells the food of your people.`,
    ],
    after: () =>
      "Done: no rule goes below this reserve. On the page “Write a rule” you can add your first rule later.",
    stuck: "Standing orders are not here yet.",
  },
  end: {
    title: "You are ready",
    why: () => [
      "You know the four things that keep a nation alive: food from your land, goods from the market, soldiers before you need them, and no more land than you can govern.",
      "A real match goes the same way, with more nations and for days or weeks. A few minutes are enough each time you look in. The link “Encyclopedia” at the top explains everything else.",
      "You can play on here as long as this match lasts, or end it now.",
    ],
  },
};

/** One thing to do, as a sentence. */
export function describeMove({ kind, pick }: Move, { catalogue }: Names): string {
  switch (kind) {
    case "panel":
      return `Open “${pick}” at the top.`;
    case "page":
      return `Go to the page “${pick}”.`;
    case "province":
      return `Choose ${catalogue.province(pick)} in the list “Province”. It has a free place.`;
    case "building":
      return `Choose “${catalogue.building(pick)}” in the list “New building”.`;
    case "build":
      return "Click “Add to the queue”.";
    case "buy":
      return "Choose “Buy”.";
    case "good":
      return `Choose ${catalogue.good(pick)} in the list “Good”.`;
    case "quantity":
      return `Type ${pick} as the quantity.`;
    case "price":
      return `Type ${pick} as the price. That is one ducat for each.`;
    case "post":
      return "Click “Post offer”.";
    case "unit":
      return `Choose “${catalogue.knowledge.unit(pick)}” in the list “New unit”.`;
    case "train":
      return "Click “Train”.";
    case "look":
      return "Compare the load with the capacity, in the frame. Then go on.";
    case "reserve":
      return `Choose ${catalogue.good(pick)} in the list “Reserve of”.`;
    case "keep":
      return `Type ${pick} as the amount to keep.`;
    case "set":
      return "Click “Set the reserve”.";
  }
}
