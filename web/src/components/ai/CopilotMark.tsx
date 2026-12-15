/*!
 * The Microsoft Copilot mark, in its own colours. The drawing is
 * copilot-color.svg from @lobehub/icons-static-svg 1.106.0
 * (https://github.com/lobehub/lobe-icons), under this licence:
 *
 *   MIT License
 *
 *   Copyright (c) 2023 LobeHub
 *
 *   Permission is hereby granted, free of charge, to any person obtaining a
 *   copy of this software and associated documentation files (the
 *   "Software"), to deal in the Software without restriction, including
 *   without limitation the rights to use, copy, modify, merge, publish,
 *   distribute, sublicense, and/or sell copies of the Software, and to permit
 *   persons to whom the Software is furnished to do so, subject to the
 *   following conditions:
 *
 *   The above copyright notice and this permission notice shall be included
 *   in all copies or substantial portions of the Software.
 *
 *   THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
 *   OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
 *   MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN
 *   NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM,
 *   DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR
 *   OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE
 *   USE OR OTHER DEALINGS IN THE SOFTWARE.
 *
 * Copilot is a trademark of the Microsoft group of companies. It is shown
 * only to name the AI tool next to the steps for connecting it.
 */
import { useId } from 'react'

const FRONT = 'M16.295 5.29l-0.242 0.986h-2.32c-1.721 0-3.22 1.197-3.638 2.902l-2.101 8.593H3.798c-2.44 0-4.229-2.342-3.637-4.761l2.106-8.612c0.557-2.274 2.556-3.87 4.85-3.87h5.54c2.44 0 4.23 2.343 3.638 4.761'
const BACK = 'M7.752 18.758l0.242-0.986h2.321c1.72 0 3.22-1.197 3.637-2.903l2.102-8.593h4.196c2.439 0 4.228 2.343 3.637 4.762l-2.107 8.611c-0.556 2.274-2.555 3.87-4.85 3.87h-5.54c-2.44 0-4.229-2.342-3.638-4.761'

/** The Copilot mark. Gradient ids are per instance, so several badges on one
 *  page do not share (and break) each other's fills. */
export function CopilotMark({ className }: { className?: string }) {
  const id = useId().replace(/:/g, '')
  const g = (n: number) => `copilot-${id}-${n}`
  return (
    <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
      <path d={FRONT} fill={`url(#${g(0)})`} />
      <path d={FRONT} fill={`url(#${g(1)})`} />
      <path d={BACK} fill={`url(#${g(2)})`} />
      <path d={BACK} fill={`url(#${g(3)})`} />
      <defs>
        <radialGradient cx="0" cy="0" r="1" gradientUnits="userSpaceOnUse" id={g(0)}
          gradientTransform="matrix(-9.77133 19.8405 38.9403 15.7727 12.674 0.587)">
          <stop offset=".25" stopColor="#109df2" />
          <stop offset=".72" stopColor="#aad445" />
          <stop offset=".97" stopColor="#ffd400" />
        </radialGradient>
        <radialGradient cx="0" cy="0" r="1" gradientUnits="userSpaceOnUse" id={g(2)}
          gradientTransform="matrix(-9.94414 20.7959 24.6537 12.5336 21.948 4.756)">
          <stop offset=".07" stopColor="#8c48ff" />
          <stop offset=".5" stopColor="#f2598a" />
          <stop offset=".9" stopColor="#ffb152" />
        </radialGradient>
        <linearGradient gradientUnits="userSpaceOnUse" id={g(1)} x1="8.275" x2="8.177" y1="0.534" y2="17.776">
          <stop stopColor="#3dcbff" />
          <stop offset=".25" stopColor="#0588f7" stopOpacity="0" />
        </linearGradient>
        <linearGradient gradientUnits="userSpaceOnUse" id={g(3)} x1="15.839" x2="15.829" y1="5.211" y2="9.907">
          <stop offset=".06" stopColor="#f8adfa" />
          <stop offset=".71" stopColor="#a86edd" stopOpacity="0" />
        </linearGradient>
      </defs>
    </svg>
  )
}
