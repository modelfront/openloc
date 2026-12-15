// The signed-in app shell: one screen high, never scrolled itself; <main>
// inside it scrolls the page. `relative` makes the shell the containing block
// of every absolute element without a positioned ancestor (a `sr-only` label,
// say), so `overflow-hidden` clips it instead of making the document taller.
export const appShellClass = 'relative h-screen flex bg-background overflow-hidden'
