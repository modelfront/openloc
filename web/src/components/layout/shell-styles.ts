// The signed-in app shell: one screen high, never scrolled itself; <main>
// inside it scrolls the page. `relative` makes the shell the containing block
// of every absolute element without a positioned ancestor (a `sr-only` label,
// say), so the overflow clips it instead of making the document taller.
// `overflow-clip`, not `overflow-hidden`: a hidden box can still be scrolled
// by `scrollIntoView`, and a wheel cannot scroll it back, so the header would
// stay cut off.
export const appShellClass = 'relative h-screen flex bg-background overflow-clip'
