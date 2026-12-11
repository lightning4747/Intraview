import './NeoMarquee.css';

export interface MarqueeItem {
  label: string;
  color: string;
}

export default function NeoMarquee({ items }: { items: readonly MarqueeItem[] }) {
  return (
    <div className="neo-marquee" aria-hidden="true">
      <div className="neo-marquee__track">
        {[0, 1].map((dup) => (
          <div className="neo-marquee__group" key={dup}>
            {items.map((item, idx) => (
              <span className="neo-marquee__item" key={`${dup}-${idx}`}>
                <span className="neo-marquee__dot" style={{ background: item.color }} />
                {item.label}
              </span>
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}
