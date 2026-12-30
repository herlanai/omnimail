export function ContactAvatar({ name }: { name: string }) {
  return (
    <span aria-hidden className="contact-initial" data-tone={(name.codePointAt(0) ?? 0) % 5}>
      {Array.from(name)[0]?.toUpperCase()}
    </span>
  )
}
