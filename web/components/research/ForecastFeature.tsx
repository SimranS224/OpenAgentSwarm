import { IntentLink } from "@/components/IntentLink";
import challenge from "@/app/research/noon/data.json";
import s from "./ForecastFeature.module.css";

export function ForecastFeature() {
  const {days,wins}=challenge;
  const growth=days.map(day=>Math.max(...day.am.map((n,i)=>day.noon[i]-n)));
  return (
    <section className={s.feature} aria-labelledby="forecast-feature">
      <div>
        <p className={s.label}>Montréal · 17 ERs · {days.length} mornings</p>
        <h2 id="forecast-feature">Which ER queue will grow the most by noon?</h2>
        <p>See how many people were waiting at 8 am. Pick one ER, then reveal what happened four hours later.</p>
        <div className={s.links}>
          <IntentLink href="/research/noon">Try the challenge →</IntentLink>
          <IntentLink href="/research/discovery">Forecast study</IntentLink>
          <IntentLink href="/research/discovery/flow">Patient journeys</IntentLink>
        </div>
      </div>
      <figure>
        <figcaption><b>{wins}<span> / {days.length}</span></b> score to beat</figcaption>
        <div className={s.spark} aria-hidden="true">{growth.map((v,i)=><i key={i} style={{height:v/Math.max(...growth)*100+"%"}}/>)}</div>
        <div className={s.range}>Largest increase each day · up to {Math.max(...growth)} people</div>
      </figure>
    </section>
  );
}
