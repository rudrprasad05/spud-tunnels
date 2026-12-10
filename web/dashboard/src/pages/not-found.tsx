import { Link } from "react-router";
import { Button } from "@/components/ui/button";
import { EmptyState, Page } from "@/components/kana/page";

export function NotFoundPage() {
  return (
    <Page>
      <EmptyState
        title="That page isn't on this device"
        description="The address may be wrong or the page may have moved."
        action={
          <Button asChild variant="outline">
            <Link to="/">Back to fleet overview</Link>
          </Button>
        }
      />
    </Page>
  );
}
