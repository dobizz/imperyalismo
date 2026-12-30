import { type FormEvent, type KeyboardEvent, useEffect, useId, useRef } from "react";
import type { ChatEntry } from "../../net/chat";
import { AboutNames } from "../encyclopedia/NameLink";
import { othersOf, type PageProps } from "./shared";

const EVERYONE = "Everyone";

/** What the players say to each other: to everyone, or between the player and one nation. */
export function MessagesPage(props: PageProps) {
  const { own, nationName, diplomacy } = props;
  const { log, busy, mute, setWith, with: partner } = diplomacy.messages;
  const id = useId();
  if (!log) {
    return <p>The messages have not arrived yet.</p>;
  }
  const between = (nation: string) => log.messages.filter((message) => isWith(message, nation));
  const name = partner ? nationName(partner) : EVERYONE;
  const muted = log.muted.has(partner);
  const label = (nation: string) => {
    const count = between(nation).length;
    const silent = log.muted.has(nation) && "muted";
    const notes = [count > 0 && String(count), silent].filter(Boolean).join(", ");
    return notes && ` (${notes})`;
  };
  return (
    <section aria-label="Messages">
      <h3>Messages</h3>
      <div className="row">
        <label htmlFor={id}>With</label>
        <select id={id} value={partner} onChange={(event) => setWith(event.target.value)}>
          <option value="">
            {EVERYONE}
            {label("")}
          </option>
          {othersOf(props).map(({ nation }) => (
            <option key={nation} value={nation}>
              {nationName(nation)}
              {label(nation)}
            </option>
          ))}
        </select>
        {partner && <AboutNames text={nationName(partner)} />}
        {partner && (
          <button
            type="button"
            className="button quiet"
            aria-disabled={busy}
            onClick={() => busy || mute(!muted)}
          >
            {muted ? "Unmute nation" : "Mute nation"}
          </button>
        )}
      </div>
      <p className="hint">
        {partner
          ? `Only you and ${name} can read this.`
          : "Every nation in the match can read this. To mute one, choose it above."}
      </p>
      {muted && (
        <p className="notice">
          You have muted {name}. You get none of their messages, and they are not told.
        </p>
      )}
      <Log
        key={partner}
        title={partner ? `Messages with ${name}` : "Messages to everyone"}
        messages={between(partner)}
        nameOf={(nation) => (nation === own ? "You" : nationName(nation))}
      />
      <Writer {...props} name={partner ? name : "everyone"} />
    </section>
  );
}

const isWith = ({ sender, recipient }: ChatEntry, nation: string) =>
  nation === "" ? recipient === "" : recipient !== "" && [sender, recipient].includes(nation);

/** The messages, oldest first. It stays at the end unless the player has scrolled up. */
function Log({
  title,
  messages,
  nameOf,
}: {
  title: string;
  messages: readonly ChatEntry[];
  nameOf: (nation: string) => string;
}) {
  const box = useRef<HTMLDivElement>(null);
  const atEnd = useRef(true);
  // biome-ignore lint/correctness/useExhaustiveDependencies: a new message moves the end.
  useEffect(() => {
    if (box.current && atEnd.current) {
      box.current.scrollTop = box.current.scrollHeight;
    }
  }, [messages.at(-1)?.id]);
  return (
    <div
      ref={box}
      className="chat"
      role="log"
      aria-label={title}
      // biome-ignore lint/a11y/noNoninteractiveTabindex: the keyboard has to scroll it.
      tabIndex={0}
      onScroll={({ currentTarget: { scrollTop, clientHeight, scrollHeight } }) => {
        atEnd.current = scrollTop + clientHeight >= scrollHeight - 8;
      }}
    >
      {messages.length === 0 && <p className="hint">There are no messages.</p>}
      {messages.map(({ id, sender, body, sentAt }) => (
        <div key={id}>
          <strong>{nameOf(sender)}</strong>{" "}
          <time className="hint" dateTime={sentAt.toISOString()}>
            {sentAt.toLocaleString([], { dateStyle: "short", timeStyle: "short" })}
          </time>
          {/* Text of a stranger: never as HTML, and no links. */}
          <p dir="auto">{body}</p>
        </div>
      ))}
    </div>
  );
}

function Writer({ name, catalogue, diplomacy }: PageProps & { name: string }) {
  const { text, setText, busy, say } = diplomacy.messages;
  const id = useId();
  const most = catalogue.diplomacy?.message_maximum;
  const length = [...text.trim()].length;
  const send = () => {
    if (!busy && length > 0) {
      say();
    }
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    send();
  };
  const onKeyDown = (event: KeyboardEvent) => {
    // While a word is composed, Enter belongs to that.
    if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
      event.preventDefault();
      send();
    }
  };
  return (
    <form className="stack" onSubmit={submit}>
      <label htmlFor={id}>Write to {name}</label>
      <textarea
        id={id}
        rows={3}
        value={text}
        aria-describedby={`${id}-length`}
        onChange={(event) => setText(event.target.value)}
        onKeyDown={onKeyDown}
      />
      <div className="row">
        <button type="submit" className="button" aria-disabled={busy}>
          Send
        </button>
        {most !== undefined && (
          <span id={`${id}-length`} className={length > most ? "blocked" : "hint"}>
            {length} of {most} characters
          </span>
        )}
      </div>
    </form>
  );
}
