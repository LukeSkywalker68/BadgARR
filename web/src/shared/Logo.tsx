import { useId } from "react";

/**
 * The BadgARR mark: Captain Badger, a pirate with a play button for an eye, in
 * Silo's colours. The same drawings as public/logo.svg and, simpler for small
 * sizes, public/favicon.svg.
 */
export function Logo({ size = 30 }: { size?: number }) {
  // The page can show the mark more than once (side bar and phone header), so each copy gets its own clip ids.
  const id = "badgarr-" + useId().replace(/[^a-zA-Z0-9_-]/g, "") + "-";
  return (
    <svg viewBox="0 0 256 256" width={size} height={size} role="img" aria-label="BadgARR">
      {size < 40 ? <Small id={id} /> : <Full id={id} />}
    </svg>
  );
}

function Full({ id }: { id: string }) {
  return (
    <>
      <rect width="256" height="256" rx="58" fill="#0142FB" />
      <circle cx="128" cy="136" r="104" fill="#1487FE" />
      <g transform="translate(-5.1 20) scale(1.04)">
        <circle cx="30" cy="98" r="11" fill="none" stroke="#FF861A" strokeWidth="5.5" />
        <clipPath id={id + "a"}>
          <path d="M29 62A27 27 0 1 1 83 62A27 27 0 1 1 29 62Z" />
        </clipPath>
        <g clipPath={`url(#${id}a)`}>
          <path fill="#16237D" d="M29 62A27 27 0 1 1 83 62A27 27 0 1 1 29 62Z" />
          <path fill="#070B3A" d="M29 35H54C42 56 44 74 60 89H29Z" opacity="0.4" />
        </g>
        <clipPath id={id + "b"}>
          <path d="M44.9 67A15.1 15.1 0 1 1 75.1 67A15.1 15.1 0 1 1 44.9 67Z" />
        </clipPath>
        <g clipPath={`url(#${id}b)`}>
          <path fill="#FF7F9B" d="M44.9 67A15.1 15.1 0 1 1 75.1 67A15.1 15.1 0 1 1 44.9 67Z" />
          <path fill="#070B3A" d="M29 35H58C52 62 54 74 64 89H29Z" opacity="0.22" />
        </g>
        <g transform="matrix(-1 0 0 1 256 0)">
          <clipPath id={id + "c"}>
            <path d="M29 62A27 27 0 1 1 83 62A27 27 0 1 1 29 62Z" />
          </clipPath>
          <g clipPath={`url(#${id}c)`}>
            <path fill="#16237D" d="M29 62A27 27 0 1 1 83 62A27 27 0 1 1 29 62Z" />
            <path fill="#070B3A" d="M29 35H54C42 56 44 74 60 89H29Z" opacity="0.4" />
          </g>
          <clipPath id={id + "d"}>
            <path d="M44.9 67A15.1 15.1 0 1 1 75.1 67A15.1 15.1 0 1 1 44.9 67Z" />
          </clipPath>
          <g clipPath={`url(#${id}d)`}>
            <path fill="#FF7F9B" d="M44.9 67A15.1 15.1 0 1 1 75.1 67A15.1 15.1 0 1 1 44.9 67Z" />
            <path fill="#070B3A" d="M29 35H58C52 62 54 74 64 89H29Z" opacity="0.22" />
          </g>
        </g>
        <clipPath id={id + "e"}>
          <path d="M128 38C172 38 208 64 215 106Q224 114 235 115Q227 124 219 126Q225 136 233 139Q222 146 214 146Q217 156 223 161Q212 166 203 164C190 192 162 212 128 212C94 212 66 192 53 164Q44 166 33 161Q39 156 42 146Q34 146 23 139Q31 136 37 126Q29 124 21 115Q32 114 41 106C48 64 84 38 128 38Z" />
        </clipPath>
        <g clipPath={`url(#${id}e)`}>
          <path fill="#FFFFFF" d="M128 38C172 38 208 64 215 106Q224 114 235 115Q227 124 219 126Q225 136 233 139Q222 146 214 146Q217 156 223 161Q212 166 203 164C190 192 162 212 128 212C94 212 66 192 53 164Q44 166 33 161Q39 156 42 146Q34 146 23 139Q31 136 37 126Q29 124 21 115Q32 114 41 106C48 64 84 38 128 38Z" />
          <clipPath id={id + "f"}>
            <path d="M128 38C172 38 208 64 215 106Q224 114 235 115Q227 124 219 126Q225 136 233 139Q222 146 214 146Q217 156 223 161Q212 166 203 164C190 192 162 212 128 212C94 212 66 192 53 164Q44 166 33 161Q39 156 42 146Q34 146 23 139Q31 136 37 126Q29 124 21 115Q32 114 41 106C48 64 84 38 128 38Z" />
          </clipPath>
          <g clipPath={`url(#${id}f)`}>
            <path fill="#16237D" d="M100 20C112 66 118 112 112 146C107 164 86 168 70 158C54 148 42 132 30 110L20 20Z" />
            <g transform="matrix(-1 0 0 1 256 0)">
              <path fill="#16237D" d="M100 20C112 66 118 112 112 146C107 164 86 168 70 158C54 148 42 132 30 110L20 20Z" />
            </g>
          </g>
          <ellipse cx="66" cy="168" rx="11" ry="6.5" fill="#FF7F9B" opacity=".55" />
          <ellipse cx="190" cy="168" rx="11" ry="6.5" fill="#FF7F9B" opacity=".55" />
          <path fill="#1B3FA8" d="M0 0H84C56 62 48 126 74 176C84 196 98 206 112 214H0Z" opacity="0.3" />
        </g>
        <circle cx="84" cy="116" r="23" fill="#FFFFFF" />
        <circle cx="85.5" cy="117" r="18.4" fill="#1B8CFF" />
        <circle cx="85.5" cy="117" r="18.4" fill="#070B3A" opacity=".25" />
        <circle cx="86" cy="120" r="14.7" fill="#1B8CFF" />
        <circle cx="86" cy="117" r="12" fill="#070B3A" />
        <circle cx="92.7" cy="108.6" r="6.2" fill="#FFFFFF" />
        <circle cx="78.5" cy="124.3" r="3" fill="#FFFFFF" />
        <path fill="none" stroke="#070B3A" strokeWidth="5" strokeLinecap="round" strokeLinejoin="round" d="M61.5 109.1Q72.5 91.2 88.6 92.5Q102.4 94.8 107 111.4" />
        <circle cx="172" cy="116" r="32" fill="#FFFFFF" />
        <clipPath id={id + "g"}>
          <path d="M145 116A27 27 0 1 1 199 116A27 27 0 1 1 145 116Z" />
        </clipPath>
        <g clipPath={`url(#${id}g)`}>
          <path fill="#FF861A" d="M145 116A27 27 0 1 1 199 116A27 27 0 1 1 145 116Z" />
          <path fill="#070B3A" d="M145 89H163.9C146.3 118.7 169.3 141.7 197.7 128.2V143H145Z" opacity="0.16" />
        </g>
        <path fill="#FFFFFF" d="M183.6 113A3.5 3.5 0 0 1 183.6 119L167.3 128.4A3.5 3.5 0 0 1 162.1 125.4L162.1 106.6A3.5 3.5 0 0 1 167.3 103.6Z" />
        <path fill="none" stroke="#FFFFFF" strokeWidth="4" strokeLinecap="round" strokeLinejoin="round" d="M180.1 96Q189.8 100.9 193.1 110.6" opacity=".75" />
        <path fill="none" stroke="#070B3A" strokeWidth="6" strokeLinecap="round" strokeLinejoin="round" d="M64 86Q76 76 92 81" />
        <path fill="none" stroke="#070B3A" strokeWidth="6" strokeLinecap="round" strokeLinejoin="round" d="M164 78Q180 74 193 85" />
        <clipPath id={id + "h"}>
          <path d="M128 142C152 142 168 156 168 172C168 190 150 200 128 200C106 200 88 190 88 172C88 156 104 142 128 142Z" />
        </clipPath>
        <g clipPath={`url(#${id}h)`}>
          <path fill="#FFFFFF" d="M0 0H256V256H0Z" />
        </g>
        <path fill="#070B3A" d="M96 172Q128 190 160 172Q160 204 128 204Q96 204 96 172Z" />
        <path fill="#EC0947" d="M108 192Q128 182 148 192Q142 202 128 202Q114 202 108 192Z" />
        <path fill="#FFFFFF" d="M101 175Q128 188.5 155 175L154 183Q128 195 102 183Z" />
        <path fill="#FF861A" d="M137 183.6L148 179.6L147.6 187.4L136.6 190.6Z" />
        <path fill="#070B3A" d="M128 146C140 146 148 150 148 156C148 164 136 171 128 171C120 171 108 164 108 156C108 150 116 146 128 146Z" />
        <path fill="#FFFFFF" d="M120 152Q128 148 137 151Q134 157 128 156.5Q122 157 120 152Z" opacity=".55" />
        <g transform="translate(25.6 0) scale(0.8)">
          <clipPath id={id + "i"}>
            <path d="M16 94C18 52 48 40 74 48C84 20 106 6 128 6C150 6 172 20 182 48C208 40 238 52 240 94C206 78 168 71 128 71C88 71 50 78 16 94Z" />
          </clipPath>
          <g clipPath={`url(#${id}i)`}>
            <path fill="#EC0947" d="M16 94C18 52 48 40 74 48C84 20 106 6 128 6C150 6 172 20 182 48C208 40 238 52 240 94C206 78 168 71 128 71C88 71 50 78 16 94Z" />
            <path fill="#070B3A" d="M0 0H112C70 26 62 60 84 100H0Z" opacity="0.26" />
          </g>
          <path fill="none" stroke="#FFFFFF" strokeWidth="5" strokeLinecap="round" strokeLinejoin="round" d="M196 58Q216 58 226 74" opacity=".35" />
          <clipPath id={id + "j"}>
            <path d="M16 94C50 78 88 71 128 71C168 71 206 78 240 94L236 106C202 91 166 84 128 84C90 84 54 91 20 106Z" />
          </clipPath>
          <g clipPath={`url(#${id}j)`}>
            <path fill="#FF861A" d="M16 94C50 78 88 71 128 71C168 71 206 78 240 94L236 106C202 91 166 84 128 84C90 84 54 91 20 106Z" />
            <path fill="#070B3A" d="M0 60H92L86 120H0Z" opacity="0.22" />
          </g>
          <path fill="#FFFFFF" d="M126.6 20.9A1.6 1.6 0 0 1 129.4 20.9L134.4 30.9A1.6 1.6 0 0 0 135.6 31.8L146.7 33.4A1.6 1.6 0 0 1 147.6 36.2L139.5 44A1.6 1.6 0 0 0 139.1 45.4L141 56.4A1.6 1.6 0 0 1 138.7 58.1L128.7 52.9A1.6 1.6 0 0 0 127.3 52.9L117.3 58.1A1.6 1.6 0 0 1 115 56.4L116.9 45.4A1.6 1.6 0 0 0 116.5 44L108.5 36.2A1.6 1.6 0 0 1 109.3 33.4L120.4 31.8A1.6 1.6 0 0 0 121.6 30.9Z" />
        </g>
      </g>
    </>
  );
}

function Small({ id }: { id: string }) {
  return (
    <>
      <rect width="256" height="256" rx="58" fill="#0142FB" />
      <g transform="translate(-9.2 14) scale(1.07)">
        <circle cx="52" cy="62" r="30" fill="#16237D" />
        <g transform="matrix(-1 0 0 1 256 0)">
          <circle cx="52" cy="62" r="30" fill="#16237D" />
        </g>
        <path fill="#FFFFFF" d="M128 38C172 38 208 64 215 106Q224 114 235 115Q227 124 219 126Q225 136 233 139Q222 146 214 146Q217 156 223 161Q212 166 203 164C190 192 162 212 128 212C94 212 66 192 53 164Q44 166 33 161Q39 156 42 146Q34 146 23 139Q31 136 37 126Q29 124 21 115Q32 114 41 106C48 64 84 38 128 38Z" />
        <clipPath id={id + "a"}>
          <path d="M128 38C172 38 208 64 215 106Q224 114 235 115Q227 124 219 126Q225 136 233 139Q222 146 214 146Q217 156 223 161Q212 166 203 164C190 192 162 212 128 212C94 212 66 192 53 164Q44 166 33 161Q39 156 42 146Q34 146 23 139Q31 136 37 126Q29 124 21 115Q32 114 41 106C48 64 84 38 128 38Z" />
        </clipPath>
        <g clipPath={`url(#${id}a)`}>
          <path fill="#16237D" d="M100 20C112 66 118 112 112 146C107 164 86 168 70 158C54 148 42 132 30 110L20 20Z" />
          <g transform="matrix(-1 0 0 1 256 0)">
            <path fill="#16237D" d="M100 20C112 66 118 112 112 146C107 164 86 168 70 158C54 148 42 132 30 110L20 20Z" />
          </g>
        </g>
        <path fill="#FFFFFF" d="M128 148C152 148 170 160 170 176C170 196 150 208 128 208C106 208 86 196 86 176C86 160 104 148 128 148Z" />
        <circle cx="81" cy="114" r="27" fill="#FFFFFF" />
        <circle cx="82" cy="115" r="21" fill="#1B8CFF" />
        <circle cx="83" cy="115" r="14" fill="#070B3A" />
        <circle cx="91" cy="106" r="7.5" fill="#FFFFFF" />
        <circle cx="175" cy="114" r="31" fill="#FF861A" />
        <path fill="#FFFFFF" d="M188.5 111.4A3 3 0 0 1 188.5 116.6L167.5 128.7A3 3 0 0 1 163 126.1L163 101.9A3 3 0 0 1 167.5 99.3Z" />
        <path fill="none" stroke="#070B3A" strokeWidth="9" strokeLinecap="round" strokeLinejoin="round" d="M100 178Q114 194 128 180Q142 194 156 178" />
        <path fill="#070B3A" d="M128 146C145 146 154 152 154 160C154 170 140 178 128 178C116 178 102 170 102 160C102 152 111 146 128 146Z" />
        <g transform="translate(18 -6) scale(0.86)">
          <path fill="#EC0947" d="M16 94C18 52 48 40 74 48C84 20 106 6 128 6C150 6 172 20 182 48C208 40 238 52 240 94C206 78 168 71 128 71C88 71 50 78 16 94Z" />
          <path fill="#FF861A" d="M16 94C50 78 88 71 128 71C168 71 206 78 240 94L235 110C201 94 166 87 128 87C90 87 55 94 21 110Z" />
          <path fill="#FFFFFF" d="M126.6 16.9A1.6 1.6 0 0 1 129.4 16.9L135.6 29.3A1.6 1.6 0 0 0 136.8 30.2L150.5 32.2A1.6 1.6 0 0 1 151.4 34.9L141.4 44.6A1.6 1.6 0 0 0 141 46L143.3 59.6A1.6 1.6 0 0 1 141 61.3L128.7 54.9A1.6 1.6 0 0 0 127.3 54.9L115 61.3A1.6 1.6 0 0 1 112.7 59.6L115 46A1.6 1.6 0 0 0 114.6 44.6L104.6 34.9A1.6 1.6 0 0 1 105.5 32.2L119.2 30.2A1.6 1.6 0 0 0 120.4 29.3Z" />
        </g>
      </g>
    </>
  );
}

export function Wordmark({ size = 30 }: { size?: number }) {
  return (
    <>
      <Logo size={size} />
      <span>
        badg<b>arr</b>
      </span>
    </>
  );
}
