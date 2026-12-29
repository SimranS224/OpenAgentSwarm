import { ResearchNav } from "@/components/research/ResearchNav";

/** Shared research navigation; page headers remain task-specific. */
export default function ResearchLayout({ children }: { children: React.ReactNode }) {
  return <ResearchNav>{children}</ResearchNav>;
}
