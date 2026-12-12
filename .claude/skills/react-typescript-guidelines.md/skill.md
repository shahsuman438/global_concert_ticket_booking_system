---
name: react-typescript-guidelines
description: Use when writing, reviewing or refactoring React code in TypeScript. Covers structure, typing, components, hooks, state, data fetching, forms, accessibility, security, performance and testing.
---

# React + TypeScript Guidelines

## How to apply

1. Read `package.json` and `tsconfig.json` first. Use only features the installed versions support.
2. Existing project conventions and libraries win over this document. Point out a conflict, don't silently rewrite.
3. Keep changes scoped to the task.
4. Justify every new dependency.
5. Before finishing, run the checks at the end and report anything that failed or was skipped.

## Project structure

- Organise by feature: `src/features/orders/{components,hooks,api,types}`.
- Keep truly shared code in `src/components`, `src/hooks` and `src/lib`.
- A feature exposes a small public surface; don't import another feature's internals.
- Colocate tests and styles with the component.
- Avoid large barrel files; they hide cycles and can slow builds.

## Naming

- Components and types: `PascalCase`. Functions and variables: `camelCase`.
- Hooks start with `use`.
- Booleans read as questions: `isLoading`, `hasError`, `canEdit`.
- Callback props are `onX`; their handlers are `handleX`.
- Follow the repo's file naming; don't mix styles.

## TypeScript

- Keep `strict` on. Consider `noUncheckedIndexedAccess`.
- No `any`. Use `unknown` and narrow it.
- Avoid `as` and `!`; if unavoidable, say why in a comment.
- Let inference work for locals; annotate exported functions and public APIs.
- Model variants with discriminated unions, not several optional flags.
- Prefer union literals to `enum`.
- Use `import type` for type-only imports.
- Validate data from outside the app (API, storage, URL) at runtime, for example with Zod, and infer the type from the schema.

```ts
type RequestState<T> =
  | { status: 'loading' }
  | { status: 'error'; error: Error }
  | { status: 'success'; data: T };
```

## Components

- Function components only (error boundaries may need a class or a library).
- One clear responsibility each. Split when logic or markup becomes hard to follow.
- Type props directly; `React.FC` isn't needed.
- Extend native props for wrappers: `React.ComponentProps<'button'>`.
- Prefer composition (`children`, slots) over many boolean props.
- Never define a component inside another component.
- Keys must be stable IDs, not array indexes, when a list can change.

```tsx
type ButtonProps = React.ComponentProps<'button'> & {
  variant?: 'primary' | 'secondary';
};

export function Button({ variant = 'primary', type = 'button', ...props }: ButtonProps) {
  return <button type={type} data-variant={variant} {...props} />;
}
```

## Hooks and effects

- Call hooks at the top level only.
- Effects are for syncing with external systems: subscriptions, timers, DOM APIs.
- Don't use an effect to derive state or to respond to a user event.
- Clean up every subscription, timer and request.
- Don't suppress `exhaustive-deps`; fix the design.
- Extract a custom hook when stateful logic is reused or obscures the component.

## State

Choose the narrowest option that works:

| Kind of state | Where it lives |
| --- | --- |
| Derived | Compute during render |
| Local UI | `useState` / `useReducer` |
| Shareable (filters, tabs, page) | URL |
| Server data | Query library or framework loader |
| App-wide, rarely changing | Context |
| Complex client state | The project's store |

- Don't copy props or server data into state.
- Don't mutate state.

## Data fetching

- Avoid hand-written fetch-in-effect. Use the framework's loaders or a library such as TanStack Query.
- Keep API calls in a typed layer, not inside JSX.
- `fetch` doesn't reject on HTTP errors: check `res.ok`.
- Handle loading, empty, error and success states.
- Place error and Suspense boundaries around sections, not only the root.

## Server components and actions (frameworks that support them)

- Keep components on the server unless they need state, effects or browser APIs.
- Put `'use client'` as low in the tree as practical.
- Treat every server action as a public endpoint: authenticate, authorise and validate.

## Forms

- Use native form elements and the project's form library for complex forms.
- Validate on the client for usability and on the server for safety.
- Disable or guard against double submission.
- Link error messages to fields with `aria-describedby`.

## Accessibility

- Use semantic HTML: `button` for actions, `a` for navigation.
- Every input has a label; every meaningful image has `alt`.
- Everything works by keyboard, with visible focus.
- Manage focus in dialogs; prefer a proven accessible component library.
- Don't rely on colour alone.

## Security

- Avoid `dangerouslySetInnerHTML`; sanitise if required.
- Validate user-supplied URLs before using them in `href` or `src`.
- No secrets in client code. Public environment variables are visible to everyone.
- Prefer `HttpOnly` cookies to `localStorage` for session tokens.
- Enforce permissions on the server; hiding a button is not security.

## Performance

- Measure with React DevTools Profiler before optimising.
- With React Compiler enabled, avoid manual memoisation unless profiling shows a need. Without it, use `memo`, `useMemo` and `useCallback` only for measured problems.
- Lazy-load routes and heavy components.
- Virtualise long lists.
- Watch bundle size and set image dimensions.

## Testing

- Use the project's runner with React Testing Library.
- Test what the user sees and does, not internal state.
- Query by role or label first; `data-testid` is a last resort.
- Use `userEvent` for interactions and `findBy*` for async UI.
- Mock at the network boundary, for example with MSW.
- Cover error and empty states. Keep a few end-to-end tests for critical flows.

## Checks before finishing

Use the repo's scripts if they exist. Otherwise:

```sh
npx tsc --noEmit        # use `tsc -b` with project references
npx eslint .
npx prettier --check .
npx vitest run          # or the project's test runner
npm run build
```

## Review checklist

- [ ] No unexplained `any`, `as` or `!`
- [ ] No unnecessary effects or duplicated state
- [ ] Loading, empty and error states handled
- [ ] Keyboard and screen reader friendly
- [ ] External data validated, no secrets in the bundle
- [ ] New behaviour is tested