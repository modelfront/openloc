import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'

type BreadcrumbItem = {
  label: ReactNode
  to?: string
  /** An ancestor whose label is a user-supplied name (an `EditableTitle`)
   *  may truncate too. Fixed ancestors like "Projects" keep their width. */
  shrink?: boolean
}

/** `trailing` sits after the current crumb — chips that qualify the page
 *  (the CAT editor: the target language, the current step and its deadline). `actions`
 *  sit at the right end of the same line, outside the <nav> — they are page
 *  controls, not crumbs. The wrapper is there with or without actions, so
 *  actions that load after the crumbs do not remount them. With both, the
 *  crumbs keep room for their chips and some of the names, and the actions
 *  move to a line of their own before they would cover the chips. */
export function Breadcrumbs({ items, trailing, actions }: { items: BreadcrumbItem[]; trailing?: ReactNode; actions?: ReactNode }) {
  return (
    <div className={actions ? `mb-4 flex items-center justify-between gap-x-3 gap-y-2 ${trailing ? 'flex-wrap' : 'max-md:flex-wrap'}` : 'mb-4'}>
      <nav
        aria-label="Breadcrumb"
        // 28rem: the editor's chips (language, step, due date) and a few
        // letters of the project and file names. It is also the width the
        // wrap is judged on, so long names truncate rather than wrap.
        className={`${actions && trailing ? 'min-w-[min(100%,28rem)] grow basis-[28rem]' : 'min-w-0'} text-sm text-gray-500 dark:text-gray-400`}
      >
        <ol className="flex items-center gap-2 max-md:flex-wrap">
          {items.map((item, index) => {
            const current = index === items.length - 1
            return (
              // The trailing crumb (the entity's own name) and ancestors marked
              // `shrink` give up width; fixed ancestors keep theirs so a long
              // name can't squeeze them into each other.
              <li key={index} className={`flex items-center gap-2 ${current || item.shrink ? 'min-w-0' : 'shrink-0'}`}>
                {index > 0 && <span aria-hidden="true">/</span>}
                {item.to ? (
                  // flex min-w-0: a truncating label inside the link is
                  // constrained by the crumb, same as the span below.
                  <Link to={item.to} className="flex min-w-0 items-center hover:text-primary">
                    {item.label}
                  </Link>
                ) : (
                  // flex, not inline: a label that truncates needs its wrapper to
                  // be a flex container, or the inner box sizes to content and
                  // spills out of the crumb.
                  <span aria-current={current ? 'page' : undefined} className="flex min-w-0 items-center text-gray-900 dark:text-gray-100">
                    {item.label}
                  </span>
                )}
              </li>
            )
          })}
          {trailing && <li className="flex shrink-0 items-center gap-1.5">{trailing}</li>}
        </ol>
      </nav>
      {actions && <div className="ml-auto flex shrink-0 items-center gap-2">{actions}</div>}
    </div>
  )
}
