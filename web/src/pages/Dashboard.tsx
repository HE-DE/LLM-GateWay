import { useNavigate } from "react-router-dom";

export default function Dashboard() {
  const navigate = useNavigate();
  const username = localStorage.getItem("username");

  const handleLogout = () => {
    localStorage.removeItem("token");
    localStorage.removeItem("username");
    navigate("/login");
  };

  return (
    <div className="p-6">
      <div className="flex justify-between items-center mb-6">
        <h1 className="text-2xl font-bold">LLM Gateway</h1>
        <div className="flex items-center gap-4">
          <span>{username}</span>
          <button
            className="border rounded-md px-4 py-2 text-sm hover:bg-gray-100"
            onClick={handleLogout}
          >
            Logout
          </button>
        </div>
      </div>
      <div className="grid grid-cols-3 gap-4">
        <div className="bg-white rounded-lg shadow p-4">
          <p className="text-3xl font-bold">--</p>
          <p className="text-gray-500 text-sm">Today Requests</p>
        </div>
        <div className="bg-white rounded-lg shadow p-4">
          <p className="text-3xl font-bold">--</p>
          <p className="text-gray-500 text-sm">Today Tokens</p>
        </div>
        <div className="bg-white rounded-lg shadow p-4">
          <p className="text-3xl font-bold">--</p>
          <p className="text-gray-500 text-sm">Active Keys</p>
        </div>
      </div>
    </div>
  );
}
