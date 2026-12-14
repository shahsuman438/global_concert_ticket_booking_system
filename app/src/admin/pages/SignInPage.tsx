import { useState, type FormEvent } from 'react'
import { ApiError } from '../../api/client'
import { HTTP_STATUS, MIN_ADMIN_LOGIN_KEY_LENGTH } from '../../constants'
import { adminApi, adminLoginKey } from '../adminClient'

function signInError(err: unknown): string {
  if (err instanceof ApiError && err.status === HTTP_STATUS.unauthorized) return 'That login key is not valid.'
  if (err instanceof ApiError && err.status === HTTP_STATUS.notFound) {
    return `The admin dashboard is not enabled on this server. Set ADMIN_LOGIN_KEY (at least ${MIN_ADMIN_LOGIN_KEY_LENGTH} characters) and restart it.`
  }
  return 'Could not reach the server. Try again.'
}

export function SignInPage() {
  const [key, setKey] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [isChecking, setIsChecking] = useState(false)

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    const value = key.trim()
    if (!value) {
      setError('Enter the login key.')
      return
    }
    if (value.length < MIN_ADMIN_LOGIN_KEY_LENGTH) {
      setError(`A login key has at least ${MIN_ADMIN_LOGIN_KEY_LENGTH} characters.`)
      return
    }
    setIsChecking(true)
    setError(null)
    try {
      await adminApi.checkLoginKey(value)
      adminLoginKey.set(value)
    } catch (err) {
      setError(signInError(err))
      setIsChecking(false)
    }
  }

  return (
    <>
      <h1>Admin sign-in</h1>
      <form className="admin-form" onSubmit={handleSubmit} noValidate>
        <div className="field">
          <label htmlFor="admin-login-key">Login key</label>
          <input
            id="admin-login-key"
            type="password"
            autoComplete="current-password"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? 'admin-login-key-error' : 'admin-login-key-hint'}
          />
          {error ? (
            <p id="admin-login-key-error" className="field__error" role="alert">
              {error}
            </p>
          ) : (
            <p id="admin-login-key-hint" className="field__hint">
              The server's ADMIN_LOGIN_KEY. It is kept only until this tab is closed.
            </p>
          )}
        </div>
        <button type="submit" disabled={isChecking}>
          {isChecking ? 'Signing in…' : 'Sign in'}
        </button>
      </form>
    </>
  )
}
