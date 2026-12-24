import { HEX_HEIGHT, HEX_WIDTH } from "../../game/hex";
import { OVERLAY_ALPHA, OVERLAY_LOOKS, type OverlayLook } from "../../game/overlayLooks";

const [W, H] = [HEX_WIDTH / 2, HEX_HEIGHT / 2];
const HEX = `0,${-H} ${W},${-H / 2} ${W},${H / 2} 0,${H} ${-W},${H / 2} ${-W},${-H / 2}`;

/** A hex as the map draws it, over the colour of farmland. It only decorates the words beside it. */
export function Swatch({ look }: { look: OverlayLook }) {
  const { fill, ink, marks } = OVERLAY_LOOKS[look] as (typeof OVERLAY_LOOKS)[number];
  const clip = `overlay-look-${look}`;
  return (
    <svg className="swatch" viewBox={`${-W} ${-H} ${2 * W} ${2 * H}`} aria-hidden="true">
      <clipPath id={clip}>
        <polygon points={HEX} />
      </clipPath>
      <g clipPath={`url(#${clip})`}>
        <polygon points={HEX} fill="#b9c27a" />
        <g opacity={OVERLAY_ALPHA} fill={ink} stroke={ink}>
          <polygon points={HEX} fill={fill} stroke="none" />
          {marks.map((mark) =>
            "radius" in mark ? (
              <circle
                key={`${mark.x} ${mark.y}`}
                cx={mark.x}
                cy={mark.y}
                r={mark.radius}
                stroke="none"
              />
            ) : (
              <line
                key={`${mark.from} ${mark.to}`}
                x1={mark.from[0]}
                y1={mark.from[1]}
                x2={mark.to[0]}
                y2={mark.to[1]}
                strokeWidth={mark.width}
              />
            ),
          )}
        </g>
      </g>
      <polygon points={HEX} fill="none" stroke="currentColor" strokeWidth={3} />
    </svg>
  );
}
