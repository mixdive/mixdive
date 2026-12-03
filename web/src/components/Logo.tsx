// The Mixdive "m." mark — the master glyph (see docs/brand/; never
// redraw it), tight-cropped so the wordmark fills its box. `size` is the
// rendered height; the width follows the mark's own aspect ratio.
const VIEW = { x: 58, y: 132, w: 284, h: 144 }

export default function Logo({ size = 22 }: { size?: number }) {
  return (
    <svg
      width={Math.round((size * VIEW.w) / VIEW.h)}
      height={size}
      viewBox={`${VIEW.x} ${VIEW.y} ${VIEW.w} ${VIEW.h}`}
      fill="none"
    >
      <g transform="translate(46.72,268.41) scale(0.112305,-0.112305)">
        <path
          d="M1210 934Q1278 1038 1371.5 1092.5Q1465 1147 1577 1147Q1770 1147 1871.0 1028.0Q1972 909 1972 682V0H1612V584Q1613 597 1613.5 611.0Q1614 625 1614 651Q1614 770 1579.0 823.5Q1544 877 1466 877Q1364 877 1308.5 793.0Q1253 709 1251 550V0H891V584Q891 770 859.0 823.5Q827 877 745 877Q642 877 586.0 792.5Q530 708 530 551V0H170V1120H530V956Q596 1051 681.5 1099.0Q767 1147 870 1147Q986 1147 1075.0 1091.0Q1164 1035 1210 934Z"
          fill="#1a1e24"
        />
      </g>
      <circle cx="308.19" cy="242.41" r="26" fill="#2a78d6" />
    </svg>
  )
}
