const ADDRESS = /https?:\/\/[^\s"<>]+/g;

/** Where an address in a sentence ends: not with the punctuation after it, but with a bracket that it opened itself. */
function trimmed(address: string): string {
  let end = address.replace(/[.,;:]+$/, "");
  while (end.endsWith(")") && end.split("(").length < end.split(")").length) {
    end = end.slice(0, -1).replace(/[.,;:]+$/, "");
  }
  return end;
}

/** The sources exactly as the content gives them. Addresses on the web are links, and nothing else is. */
export function Sources({ sources }: { sources: readonly string[] }) {
  return (
    <ul className="sources">
      {sources.map((source) => (
        <li key={source}>
          <Source text={source} />
        </li>
      ))}
    </ul>
  );
}

function Source({ text }: { text: string }) {
  const addresses = [...text.matchAll(ADDRESS)].map((match) => ({
    start: match.index,
    address: trimmed(match[0]),
  }));
  const ends = [0, ...addresses.map(({ start, address }) => start + address.length)];
  return (
    <>
      {addresses.map(({ start, address }, i) => (
        <span key={start}>
          {text.slice(ends[i], start)}
          <a href={address} target="_blank" rel="noopener noreferrer">
            {address}
          </a>
        </span>
      ))}
      {text.slice(ends.at(-1))}
    </>
  );
}
