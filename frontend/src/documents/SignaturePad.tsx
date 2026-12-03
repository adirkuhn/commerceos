import { useEffect, useRef, useState, type PointerEvent } from 'react'

// A box to draw a signature in with a mouse, pen or finger. onChange gets
// the drawing as a PNG data URL once something is drawn, null when it is
// cleared.
export function SignaturePad({ label, clearLabel, onChange, width = 480, height = 160 }: {
  label: string
  clearLabel: string
  onChange: (png: string | null) => void
  width?: number
  height?: number
}) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const drawing = useRef(false)
  const [drawn, setDrawn] = useState(false)

  useEffect(() => {
    const ctx = canvas.current?.getContext('2d')
    if (!ctx) return
    ctx.lineWidth = 2.2
    ctx.lineCap = 'round'
    ctx.lineJoin = 'round'
    ctx.strokeStyle = '#111827'
  }, [])

  const at = (e: PointerEvent<HTMLCanvasElement>) => {
    const c = e.currentTarget
    const r = c.getBoundingClientRect()
    return { x: ((e.clientX - r.left) * c.width) / r.width, y: ((e.clientY - r.top) * c.height) / r.height }
  }

  const start = (e: PointerEvent<HTMLCanvasElement>) => {
    const ctx = e.currentTarget.getContext('2d')
    if (!ctx) return
    e.currentTarget.setPointerCapture?.(e.pointerId)
    drawing.current = true
    const p = at(e)
    ctx.beginPath()
    ctx.moveTo(p.x, p.y)
    ctx.lineTo(p.x + 0.1, p.y + 0.1)
    ctx.stroke()
  }

  const move = (e: PointerEvent<HTMLCanvasElement>) => {
    if (!drawing.current) return
    const ctx = e.currentTarget.getContext('2d')
    if (!ctx) return
    const p = at(e)
    ctx.lineTo(p.x, p.y)
    ctx.stroke()
  }

  const end = (e: PointerEvent<HTMLCanvasElement>) => {
    if (!drawing.current) return
    drawing.current = false
    setDrawn(true)
    onChange(e.currentTarget.toDataURL('image/png'))
  }

  const clear = () => {
    const c = canvas.current
    c?.getContext('2d')?.clearRect(0, 0, c.width, c.height)
    setDrawn(false)
    onChange(null)
  }

  return (
    <div>
      <canvas ref={canvas} width={width} height={height} role="img" aria-label={label} data-testid="signature-pad"
        onPointerDown={start} onPointerMove={move} onPointerUp={end} onPointerLeave={end}
        className="block w-full max-w-full rounded-lg border border-dashed border-line bg-white touch-none cursor-crosshair"
        style={{ aspectRatio: `${width} / ${height}` }} />
      <div className="mt-1 flex justify-end">
        <button type="button" onClick={clear} disabled={!drawn} className="text-2xs font-medium text-accent hover:underline disabled:opacity-40 disabled:no-underline">
          {clearLabel}
        </button>
      </div>
    </div>
  )
}
