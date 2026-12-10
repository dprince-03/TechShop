import { connection } from "next/server";

import { PageHead } from "@/components/PageHead";
import { CarForm } from "@/features/cars/components/CarForm";
import { listSellers } from "@/features/cars/server";
import { requireStaff } from "@/features/session/server";

export const metadata = { title: "New car listing | TechShop Staff" };

export default async function NewCarPage() {
  await connection();
  await requireStaff("cars.manage");
  const sellers = await listSellers();
  return (
    <div className="stack stack--lg">
      <PageHead
        title="New car listing"
        description="Saved as a draft. Add photos, papers and an inspection before you publish."
      />
      <section className="card card--roomy">
        <CarForm sellers={sellers} />
      </section>
    </div>
  );
}
