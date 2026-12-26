import { createContext, useContext } from 'react'
import type { User } from '../api/client'

export type Auth = {
  /** undefined while we are still asking the server. */
  user: User | null | undefined
  setUser: (user: User | null) => void
}

export const AuthContext = createContext<Auth>({ user: undefined, setUser: () => {} })
export const useAuth = () => useContext(AuthContext)
