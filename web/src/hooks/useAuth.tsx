import { createContext, useContext, useState, useEffect, useCallback, ReactNode } from 'react'
import { api, setToken, getToken } from '../api/client'

interface AuthState {
  username: string | null
  role: string | null
  usingDefaultPassword: boolean
  loading: boolean
  login: (username: string, password: string) => Promise<void>
  logout: () => void
}

const AuthContext = createContext<AuthState>({
  username: null,
  role: null,
  usingDefaultPassword: false,
  loading: true,
  login: async () => {},
  logout: () => {},
})

export function AuthProvider({ children }: { children: ReactNode }) {
  const [username, setUsername] = useState<string | null>(null)
  const [role, setRole] = useState<string | null>(null)
  const [usingDefaultPassword, setUsingDefaultPassword] = useState<boolean>(false)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    if (getToken()) {
      api.me()
        .then(data => {
          setUsername(data.username)
          setRole(data.role)
          setUsingDefaultPassword(data.using_default_password || false)
        })
        .catch(() => {
          setToken(null)
        })
        .finally(() => setLoading(false))
    } else {
      setLoading(false)
    }
  }, [])

  // Proactive refresh before expiry
  useEffect(() => {
    const tokenExpiry = (token: string | null): number | null => {
      if (!token) return null
      try {
        const payload = JSON.parse(atob(token.split('.')[1]))
        return typeof payload.exp === 'number' ? payload.exp * 1000 : null
      } catch {
        return null
      }
    }

    const onFocus = async () => {
      const exp = tokenExpiry(getToken())
      if (exp && exp - Date.now() < 60 * 60 * 1000) { // < 1h remaining
        try {
          await api.refresh()
        } catch {
          // refresh failure handled by request() on next API call
        }
      }
    }
    window.addEventListener('focus', onFocus)
    return () => window.removeEventListener('focus', onFocus)
  }, [])

  const login = useCallback(async (user: string, pass: string) => {
    const data = await api.login(user, pass)
    setToken(data.token)
    setUsername(data.username)
    setRole(data.role)
    setUsingDefaultPassword(false)
  }, [])

  const logout = useCallback(() => {
    setToken(null)
    setUsername(null)
    setRole(null)
    setUsingDefaultPassword(false)
  }, [])

  return (
    <AuthContext.Provider value={{ username, role, usingDefaultPassword, loading, login, logout }}>
      {children}
    </AuthContext.Provider>
  )
}

export function useAuth() {
  return useContext(AuthContext)
}
