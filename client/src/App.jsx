import { useEffect, useState } from 'react'

// Halaman sementara: memastikan frontend tersambung ke backend.
// Layar sungguhan dibangun mulai 22 Des sesuai jadwal.
export default function App() {
  const [api, setApi] = useState('memeriksa...')

  useEffect(() => {
    fetch('/api/health')
      .then((res) => (res.ok ? res.json() : Promise.reject(res.status)))
      .then((data) => setApi(data.status === 'ok' ? 'tersambung' : 'bermasalah'))
      .catch(() => setApi('tidak tersambung'))
  }, [])

  return (
    <main className="wrap">
      <h1>TakTertinggal</h1>
      <p className="tagline">Siaga di rumah, tak ada warga yang tertinggal.</p>
      <p className="status" role="status">
        Status server: <strong>{api}</strong>
      </p>
    </main>
  )
}
