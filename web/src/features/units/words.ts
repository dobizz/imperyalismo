import { CommandResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";

/** Says why an order to units did not work, or nothing if it did. */
export function describeRefusal(outcome: CommandOutcome): string {
  switch (outcome.status) {
    case "accepted":
      return "";
    case "unanswered":
      return "The connection was lost, so the order may not have arrived.";
    case "not-sent":
      return "The order could not be sent.";
    case "rejected":
      switch (outcome.code) {
        case CommandResultCode.INVALID_TARGET:
          return "Some of those units can no longer be given orders.";
        case CommandResultCode.NOT_ABLE:
          return "None of those units could ever get there.";
        case CommandResultCode.RATE_LIMITED:
          return "You are giving orders too fast.";
        default:
          return "The server refused the order.";
      }
  }
}
