import type { UserDTO } from '../api/types';
import DotGrid from '../components/DotGrid';
import { CREDIT_COSTS } from '../shared/credits';
import './PricingScreen.css';

export interface PricingScreenProps {
  user: UserDTO;
}

const pricingTiers = [
  {
    id: 'roast',
    tag: 'QUICK FEEDBACK',
    title: 'Resume Roast',
    cost: `${CREDIT_COSTS.roast} credit`,
    accent: '#FF4A1C',
    accentText: '#FFFFFF',
    description:
      'Brutally honest line-by-line critique, burn score, and spice control across your resume.',
  },
  {
    id: 'improve',
    tag: 'REWRITE STUDIO',
    title: 'Resume Improve',
    cost: `${CREDIT_COSTS.improve} credit`,
    accent: '#FFD23F',
    accentText: '#111111',
    description:
      'Actionable before-and-after bullet rewrites with live preview and print-ready PDF export.',
  },
  {
    id: 'interview',
    tag: 'VOICE PRACTICE',
    title: 'Voice Mock Interview',
    cost: `${CREDIT_COSTS.interview} credits`,
    accent: '#7B5CFF',
    accentText: '#FFFFFF',
    description:
      'Real-time AI voice interview tailored to your resume, with live transcript and feedback report.',
  },
];

export default function PricingScreen({ user }: PricingScreenProps) {
  const balanceUnit = user.creditBalance === 1 ? 'CREDIT' : 'CREDITS';

  return (
    <div className="pricing-page">
      <DotGrid
        className="pricing-dots"
        dotSize={3.5}
        gap={18}
        baseColor="#C8C8C0"
        activeColor="#2B4CFF"
        proximity={130}
        shockRadius={220}
        shockStrength={4}
        swell={1.4}
        opacity={0.7}
        style={{ position: 'absolute', inset: '0', pointerEvents: 'none' }}
      />

      <div className="pricing-shell">
        <header className="pricing-header">
          <a href="#/" className="pricing-back">
            <svg
              width="16"
              height="16"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2.2"
              strokeLinecap="round"
              strokeLinejoin="round"
              aria-hidden="true"
            >
              <path d="M15 18 9 12l6-6" />
            </svg>
            Back
          </a>
          <span className="pricing-balance">
            {user.creditBalance} {balanceUnit}
          </span>
        </header>

        <section className="pricing-intro">
          <span className="pricing-kicker">CREDITS &bull; PRICING</span>
          <h1>simple credit pricing.</h1>
          <p>
            Every account starts with <strong>5 credits</strong> on sign-up. Re-opening past roast
            or improve results from your history never spends extra credits.
          </p>
        </section>

        <section className="pricing-grid" aria-label="Credit pricing breakdown">
          {pricingTiers.map((tier) => (
            <article key={tier.id} className="pricing-card">
              <div className="pricing-card__top">
                <span className="pricing-card__tag">{tier.tag}</span>
                <span
                  className="pricing-card__cost"
                  style={{ background: tier.accent, color: tier.accentText }}
                >
                  {tier.cost}
                </span>
              </div>
              <h2>{tier.title}</h2>
              <p>{tier.description}</p>
            </article>
          ))}
        </section>

        <section className="pricing-topup" aria-labelledby="pricing-topup-title">
          <div>
            <span className="pricing-kicker">TOP-UP PACKS</span>
            <h2 id="pricing-topup-title">Paid credit packs are coming soon.</h2>
            <p>
              Intraview is currently in beta with 5 free starter credits per account ({user.email}).
              Self-serve top-up packs will be available here soon — in the meantime, your existing
              roast and improve history remains free to revisit anytime.
            </p>
          </div>
          <a href="#/" className="pricing-cta">
            Return to workspace
          </a>
        </section>
      </div>
    </div>
  );
}
