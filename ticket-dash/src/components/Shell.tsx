import { useEffect, useState } from 'react'
import { Link, NavLink, Outlet } from 'react-router'
import { getMe, logout, type User } from '../api/client'
import { AuthContext } from './auth'
import { LoginDialog } from './LoginDialog'
import styles from './Shell.module.css'

/** The frame around every page. It also knows who is logged in. */
export function Shell() {
  const [user, setUser] = useState<User | null | undefined>(undefined)
  const [loginOpen, setLoginOpen] = useState(false)

  useEffect(() => {
    // If we cannot ask, carry on as a guest. Browsing needs no login.
    getMe().then(setUser, () => setUser(null))
  }, [])

  return (
    <AuthContext value={{ user, setUser }}>
      <header className={styles.header}>
        <Link to="/" className={styles.brand}>
          Ticket booking
        </Link>
        <nav>
          <NavLink to="/" end>
            Events
          </NavLink>
          <NavLink to="/tickets">My tickets</NavLink>
          {user && (
            <button className="quiet" onClick={() => logout().then(() => setUser(null), () => {})}>
              Log out
            </button>
          )}
          {user === null && (
            <button className="quiet" onClick={() => setLoginOpen(true)}>
              Log in
            </button>
          )}
        </nav>
      </header>
      <main className={styles.main}>
        <Outlet />
      </main>
      {loginOpen && user === null && <LoginDialog onClose={() => setLoginOpen(false)} />}
    </AuthContext>
  )
}
