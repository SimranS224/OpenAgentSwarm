import Forecast from "./Forecast";

export const metadata = {
  title:"PatientFlowBench · Québec ER forecasts",
  description:"Test a four-hour forecast on emergency department queues across Québec."
};

export default function DiscoveryPage() {
  return <Forecast />;
}
