import records from "@/data/research/credits.json";
import { validateLedger } from "@/lib/researchCredits";
export const ledger = validateLedger(records);
