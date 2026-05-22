export default function Providers() {
  return <Page title="Providers" />;
}

function Page({ title }: { title: string }) {
  return <h1 className="text-2xl font-semibold">{title}</h1>;
}
