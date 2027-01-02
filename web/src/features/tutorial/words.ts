/** All that the tutorial says. Names of the content are marked, so that they open their pages. */

import { inText, t } from "../../i18n";
import { formatMoney } from "../economy/amounts";
import type { Catalogue } from "../economy/catalogue";
import { pageName, panelName } from "../panel/panels";
import { formatMinutes } from "../technology/time";
import type { Move, Seen, StepId } from "./steps";

export const TITLE = t("tutorial.tutorial");
/** The button that shows and hides the guide. */
export const GUIDE = t("tutorial.guide");
export const PLAY = t("tutorial.playTheTutorial");

export const OFFER = {
  title: t("tutorial.newHere"),
  text: t("tutorial.learnTheGameInAShort"),
  later: t("tutorial.notNow"),
  running: t("tutorial.yourTutorialGoesOnYouCan"),
  suspended: t("tutorial.yourTutorialIsSuspendedBecause"),
  proceed: t("tutorial.continueTheTutorial"),
  end: t("tutorial.endTheTutorial"),
} as const;

export const LEAVE = {
  title: t("tutorial.endTheTutorial2"),
  text: t("tutorial.thisMatchEndsAndNothingOf"),
} as const;

export const OVER = {
  title: t("tutorial.theTutorialIsOver"),
  text: t("tutorial.aTutorialHasNoResultsAnd"),
  again: t("tutorial.playTheTutorialAgain"),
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

const time = (building: string, { catalogue }: Names) => {
  const info = catalogue.info(building);
  return info ? formatMinutes(info.minutes) : t("tutorial.aWhile");
};

export const STEP_WORDS: Readonly<Record<StepId, StepWords>> = {
  welcome: {
    title: t("tutorial.welcome"),
    why: ({ nationName }, { nation }) => [
      t("tutorial.youLeadAndAComputerPlayer", { nation: nationName(nation) }),
      t("tutorial.theGameRunsInRealTime"),
      t("tutorial.theButtonsAtTheTopOpen"),
    ],
  },
  food: {
    title: t("tutorial.feedYourPeople"),
    why: ({ catalogue }) => [
      t("tutorial.yourPeopleEatEveryMinuteWithout", { good: inText(catalogue.good("grain")) }),
    ],
    after: (names) => t("tutorial.doneTheOrderIsInThe", { time: time("grain_farm", names) }),
    stuck: t("tutorial.noProvinceOfYoursHasA"),
  },
  trade: {
    title: t("tutorial.buyOnTheWorldMarket"),
    why: ({ catalogue }) => {
      const good = inText(catalogue.good("timber"));
      const price = catalogue.referencePrice("timber");
      return [
        t("tutorial.noNationHasEverythingWhatYou", { good }),
        t("tutorial.anOfferToBuyNamesThe"),
        ...(price ? [t("tutorial.theRulesValueAUnitOf", { good, price: formatMoney(price) })] : []),
      ];
    },
    after: () => t("tutorial.doneYourOfferIsOnThe", { page: t("market.yourOffers") }),
    stuck: t("tutorial.yourNationHasDebtsSoIt"),
  },
  sawmill: {
    title: t("tutorial.prepareYourDefence"),
    why: ({ catalogue }) => [
      t("tutorial.soldiersNeedEquipmentForYourFirst", {
        good: inText(catalogue.good("lumber")),
        input: inText(catalogue.good("timber")),
      }),
    ],
    after: (names) => t("tutorial.doneTheSawmillIsInThe", { time: time("sawmill", names) }),
    stuck: t("tutorial.noProvinceOfYoursHasA2"),
  },
  soldiers: {
    title: t("tutorial.trainSoldiers"),
    why: () => [t("tutorial.aTownWithSoldiersInIt")],
    after: () => t("tutorial.doneYourSoldiersAreOnTheir"),
    stuck: t("tutorial.yourNationCanTrainNoSoldiers"),
  },
  attack: {
    title: t("tutorial.whatAnAttackLooksLike"),
    why: () => [
      t("tutorial.nobodyCanAttackYouWithoutDeclaring", { page: t("app.account") }),
      t("tutorial.thenEnemiesMarchToATown"),
      t("tutorial.whatHelpsSoldiersInTheTown"),
    ],
  },
  governance: {
    title: t("tutorial.doNotGrowTooFast"),
    why: () => [t("tutorial.eachProvinceAddsToTheLoad"), t("tutorial.soLookHereBeforeYouTake")],
    stuck: t("tutorial.theNumbersAreNotHereYet"),
  },
  reserve: {
    title: t("tutorial.ruleWhileYouSleep"),
    why: ({ catalogue }) => [
      t("tutorial.standingOrdersAreRulesThatWork", { good: inText(catalogue.good("grain")) }),
    ],
    after: () => t("tutorial.doneNoRuleGoesBelowThis", { page: t("orders.writeARule") }),
    stuck: t("tutorial.standingOrdersAreNotHereYet"),
  },
  end: {
    title: t("tutorial.youAreReady"),
    why: () => [
      t("tutorial.youKnowTheFourThingsThat"),
      t("tutorial.aRealMatchGoesTheSame", { page: t("encyclopedia.encyclopedia") }),
      t("tutorial.youCanPlayOnHereAs"),
    ],
  },
};

/** One thing to do, as a sentence. It calls every control by the text that stands on it. */
export function describeMove({ kind, pick }: Move, { catalogue }: Names): string {
  switch (kind) {
    case "panel":
      return t("tutorial.openAtTheTop", { name: panelName(pick) });
    case "page":
      return t("tutorial.goToThePage", { name: pageName(pick) });
    case "province":
      return t("tutorial.chooseInTheListProvinceIt", {
        choice: catalogue.province(pick),
        list: t("economy.province"),
      });
    case "building":
      return t("tutorial.chooseQuotedInTheList", {
        choice: catalogue.building(pick),
        list: t("economy.newBuilding"),
      });
    case "build":
      return t("tutorial.click", { name: t("economy.addToTheQueue") });
    case "buy":
      return t("tutorial.choose", { name: t("market.buy") });
    case "good":
      return t("tutorial.chooseInTheList", {
        choice: catalogue.good(pick),
        list: t("market.good"),
      });
    case "quantity":
      return t("tutorial.typeAsTheQuantity", { amount: pick });
    case "price":
      return t("tutorial.typeAsThePriceThatIs", { amount: pick });
    case "post":
      return t("tutorial.click", { name: t("market.postOffer") });
    case "unit":
      return t("tutorial.chooseQuotedInTheList", {
        choice: catalogue.knowledge.unit(pick),
        list: t("military.newUnit"),
      });
    case "train":
      return t("tutorial.click", { name: t("military.train") });
    case "look":
      return t("tutorial.compareTheLoadWithTheCapacity");
    case "reserve":
      return t("tutorial.chooseInTheList", {
        choice: catalogue.good(pick),
        list: t("orders.reserveOf"),
      });
    case "keep":
      return t("tutorial.typeAsTheAmountToKeep", { amount: pick });
    case "set":
      return t("tutorial.click", { name: t("orders.setTheReserve") });
  }
}
