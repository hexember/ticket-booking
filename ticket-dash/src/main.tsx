import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { createBrowserRouter, Link, RouterProvider } from 'react-router'
import { Shell } from './components/Shell'
import './index.css'
import { EventPage } from './pages/EventPage'
import { EventsPage } from './pages/EventsPage'
import { ShowPage } from './pages/ShowPage'
import { TicketsPage } from './pages/TicketsPage'

const router = createBrowserRouter([
  {
    element: <Shell />,
    children: [
      { path: '/', element: <EventsPage /> },
      { path: '/events/:id', element: <EventPage /> },
      { path: '/shows/:id', element: <ShowPage /> },
      { path: '/tickets', element: <TicketsPage /> },
      { path: '*', element: <p>There is no page here. <Link to="/">See all events</Link></p> },
    ],
  },
])

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <RouterProvider router={router} />
  </StrictMode>,
)
