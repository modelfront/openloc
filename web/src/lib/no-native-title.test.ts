// The app never shows the browser's own `title` popup: hover hints use the
// app's tooltip (`tooltip` on Button / Chip, `<Hint>` around any element,
// `data-tooltip` on DOM built outside React).
//
// A JSX `title` is a native popup when the prop it lands on is React's own
// `title` attribute — on a plain element, or on a component whose props come
// from `ComponentProps<'button'>` and friends and reach the DOM. A component's
// own `title` prop (a page or dialog heading) is fine. Only the type checker
// can tell the two apart, so this test builds a TypeScript program.

import { describe, it, expect, beforeAll } from 'vitest'
import ts from 'typescript'
import path from 'node:path'

const webRoot = path.resolve(__dirname, '../..')
const srcRoot = path.join(webRoot, 'src')
const REACT_TYPES = `${path.sep}node_modules${path.sep}@types${path.sep}react${path.sep}`

function isTestFile(file: string): boolean {
  return /\.test\.tsx?$/.test(file)
}

function rel(file: string): string {
  return path.relative(webRoot, file)
}

function where(sf: ts.SourceFile, node: ts.Node): string {
  return `${rel(sf.fileName)}:${sf.getLineAndCharacterOfPosition(node.getStart(sf)).line + 1}`
}

function fromReactTypes(symbol: ts.Symbol | undefined): boolean {
  const decl = symbol?.declarations?.[0]
  return !!decl && decl.getSourceFile().fileName.includes(REACT_TYPES)
}

/** JSX `title` attributes that land on React's own `title` attribute, and
 *  spreads of an object that sets a `title` onto an element without a
 *  `title` prop of its own (`<Chip {...props}>` where `props.title` is ours). */
function nativeTitleProps(program: ts.Program, files: (f: string) => boolean): string[] {
  const checker = program.getTypeChecker()
  const found: string[] = []
  for (const sf of program.getSourceFiles()) {
    if (sf.isDeclarationFile || !files(sf.fileName)) continue
    const visit = (node: ts.Node) => {
      // An iframe's title is its accessible name; the pointer over it is in
      // the frame's own page, so the browser shows no popup for it.
      if (ts.isJsxAttribute(node) && node.name.getText(sf) === 'title' && node.parent.parent.tagName.getText(sf) !== 'iframe') {
        const props = checker.getContextualType(node.parent)
        if (fromReactTypes(props?.getProperty('title'))) found.push(where(sf, node))
      }
      if (ts.isJsxSpreadAttribute(node)) {
        const spread = checker.getTypeAtLocation(node.expression).getProperty('title')
        // A `title` typed by React itself is a pass-through of props (`{...props}`):
        // its call sites are checked above.
        if (spread && !fromReactTypes(spread)) {
          const target = checker.getContextualType(node.parent)?.getProperty('title')
          if (!target || fromReactTypes(target)) found.push(where(sf, node))
        }
      }
      ts.forEachChild(node, visit)
    }
    visit(sf)
  }
  return found
}

const ATTRIBUTE_CALLS = new Set(['Decoration.inline', 'Decoration.node', 'mergeAttributes'])

/** `title` set on DOM built by hand: `el.title = …`, `setAttribute('title', …)`,
 *  or a `title` key in ProseMirror decoration / node attributes. A document's
 *  title (the page name) and an iframe's (its accessible name) are no popup. */
function domTitles(program: ts.Program, sf: ts.SourceFile): string[] {
  const checker = program.getTypeChecker()
  const noPopup = (target: ts.Expression) => {
    const name = checker.getTypeAtLocation(target).getSymbol()?.getName()
    return name === 'Document' || name === 'HTMLIFrameElement'
  }
  const found: string[] = []
  const visit = (node: ts.Node) => {
    if (
      ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.EqualsToken &&
      ts.isPropertyAccessExpression(node.left) && node.left.name.text === 'title' &&
      !noPopup(node.left.expression)
    ) found.push(where(sf, node))
    if (ts.isCallExpression(node)) {
      const callee = node.expression.getText(sf)
      const [first] = node.arguments
      if (callee.endsWith('setAttribute') && first && ts.isStringLiteral(first) && first.text === 'title') found.push(where(sf, node))
      if (ATTRIBUTE_CALLS.has(callee)) {
        for (const arg of node.arguments) {
          if (!ts.isObjectLiteralExpression(arg)) continue
          for (const p of arg.properties) {
            if (p.name && ts.isIdentifier(p.name) && p.name.text === 'title') found.push(where(sf, p))
            if (p.name && ts.isStringLiteral(p.name) && p.name.text === 'title') found.push(where(sf, p))
          }
        }
      }
    }
    ts.forEachChild(node, visit)
  }
  visit(sf)
  return found
}

function appConfig(): ts.ParsedCommandLine {
  const configPath = path.join(webRoot, 'tsconfig.app.json')
  const parsed = ts.getParsedCommandLineOfConfigFile(configPath, {}, {
    ...ts.sys,
    onUnRecoverableConfigFileDiagnostic: d => { throw new Error(ts.flattenDiagnosticMessageText(d.messageText, '\n')) },
  })
  if (!parsed) throw new Error('could not read tsconfig.app.json')
  return parsed
}

function appProgram(): ts.Program {
  const { fileNames, options } = appConfig()
  return ts.createProgram(fileNames, options)
}

/** A program over one in-memory .tsx file, with the app's compiler options
 *  and the real React types. */
function fixtureProgram(source: string): { program: ts.Program; file: string } {
  const base = appConfig().options
  const file = path.join(srcRoot, '__native_title_fixture.tsx')
  const host = ts.createCompilerHost(base)
  const readFile = host.readFile.bind(host)
  const fileExists = host.fileExists.bind(host)
  const getSourceFile = host.getSourceFile.bind(host)
  host.readFile = f => (f === file ? source : readFile(f))
  host.fileExists = f => f === file || fileExists(f)
  host.getSourceFile = (f, lang, ...rest) =>
    f === file ? ts.createSourceFile(f, source, lang, true, ts.ScriptKind.TSX) : getSourceFile(f, lang, ...rest)
  return { program: ts.createProgram([file], { ...base, noEmit: true }, host), file }
}

describe('no native title popups', () => {
  let program: ts.Program

  beforeAll(() => {
    program = appProgram()
  }, 120_000)

  it('no JSX title reaches the DOM', () => {
    const found = nativeTitleProps(program, f => f.startsWith(srcRoot) && f.endsWith('.tsx') && !isTestFile(f))
    expect(found, 'Use the `tooltip` prop (Button, Chip) or wrap the element in <Hint label=…> from @/components/ui/tooltip').toEqual([])
  }, 30_000)

  it('no title on DOM built outside React', () => {
    const found = program.getSourceFiles()
      .filter(sf => sf.fileName.startsWith(srcRoot) && !isTestFile(sf.fileName))
      .flatMap(sf => domTitles(program, sf))
    expect(found, 'Set the data-tooltip attribute (DATA_TOOLTIP from @/components/ui/data-tooltip-layer) instead').toEqual([])
  })

  it('the checks catch native titles and leave heading props alone', () => {
    const { program: fixture, file } = fixtureProgram(`
      import type { ComponentProps } from 'react'
      function Forwards(props: ComponentProps<'button'>) { return <button {...props} /> }
      function Heading({ title }: { title: string }) { return <h2>{title}</h2> }
      export const A = () => <span title="native" />
      export const B = () => <Forwards title="native" />
      export const C = () => <Heading title="a heading" />
      const props = { title: 'native' }
      export const E = () => <span {...props} />
      export function d(el: HTMLElement) { el.title = 'native'; el.setAttribute('title', 'native'); document.title = 'page' }
      export const F = () => <iframe title="Document preview" />
      export function g(doc: Document, frame: HTMLIFrameElement) { doc.title = 'page'; frame.title = 'name' }
    `)
    const sf = fixture.getSourceFile(file)!
    const jsx = nativeTitleProps(fixture, f => f === file).map(w => w.split(':').pop())
    expect(jsx).toEqual(['5', '6', '9'])
    expect(domTitles(fixture, sf).map(w => w.split(':').pop())).toEqual(['10', '10'])
  }, 60_000)
})

