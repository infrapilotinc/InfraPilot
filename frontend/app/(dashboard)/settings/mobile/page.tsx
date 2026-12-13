"use client";

import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { formatDistanceToNow } from "date-fns";
import { AlertTriangle, CheckCircle2, Copy, Loader2, QrCode, RefreshCw, Smartphone, Trash2 } from "lucide-react";
import { api, defaultInstanceURL, MobilePairing } from "@/lib/api";
import { Card } from "@/components/ui/Card";

function isLocalHost(raw: string): boolean {
  try {
    const host = new URL(raw).hostname;
    return host === "localhost" || host === "127.0.0.1" || host === "::1" || host === "[::1]" || host.endsWith(".localhost");
  } catch {
    return false;
  }
}

function isHTTPS(raw: string): boolean {
  try {
    return new URL(raw).protocol === "https:";
  } catch {
    return false;
  }
}

function useSecondsLeft(expiresAt: string | undefined): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!expiresAt) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [expiresAt]);
  if (!expiresAt) return 0;
  return Math.max(0, Math.round((new Date(expiresAt).getTime() - now) / 1000));
}

function PairingCard() {
  const queryClient = useQueryClient();
  const [instanceURL, setInstanceURL] = useState("");
  const [pairing, setPairing] = useState<MobilePairing | null>(null);
  const [pairedName, setPairedName] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const knownDevices = useRef<Set<string> | null>(null);

  useEffect(() => setInstanceURL(defaultInstanceURL()), []);

  const secondsLeft = useSecondsLeft(pairing?.expires_at);
  const expired = pairing !== null && secondsLeft === 0;

  // While a QR code is on screen, watch for the phone to show up.
  const { data: devices } = useQuery({
    queryKey: ["mobileDevices"],
    queryFn: () => api.listMobileDevices(),
    refetchInterval: pairing && !expired ? 3000 : false,
  });

  useEffect(() => {
    if (!devices) return;
    if (!pairing) {
      knownDevices.current = new Set(devices.map((d) => d.id));
      return;
    }
    const fresh = devices.find((d) => !knownDevices.current?.has(d.id));
    if (fresh) {
      setPairedName(fresh.name);
      setPairing(null);
      knownDevices.current = new Set(devices.map((d) => d.id));
    }
  }, [devices, pairing]);

  const create = useMutation({
    mutationFn: () => api.createMobilePairing(instanceURL),
    onSuccess: (data) => {
      knownDevices.current = new Set((devices ?? []).map((d) => d.id));
      setPairedName(null);
      setPairing(data);
      queryClient.invalidateQueries({ queryKey: ["mobileDevices"] });
    },
  });

  const copyLink = () => {
    if (!pairing) return;
    navigator.clipboard.writeText(pairing.pairing_uri);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  };

  const mm = Math.floor(secondsLeft / 60);
  const ss = String(secondsLeft % 60).padStart(2, "0");

  return (
    <Card>
      <Card.Header>
        <div className="flex items-center gap-3">
          <div className="p-2 bg-primary-500/10 rounded-lg">
            <QrCode className="h-5 w-5 text-primary-500" />
          </div>
          <div>
            <h2 className="text-lg font-semibold text-gray-900 dark:text-white">Connect the mobile app</h2>
            <p className="text-sm text-gray-600 dark:text-gray-400">
              Open the InfraPilot app, tap <span className="font-medium">Add instance</span> and scan the code.
            </p>
          </div>
        </div>
      </Card.Header>
      <Card.Body>
        <div className="space-y-4">
          <div>
            <label htmlFor="instance-url" className="block text-sm font-medium text-gray-700 dark:text-gray-300 mb-1">
              Address your phone uses to reach this instance
            </label>
            <input
              id="instance-url"
              type="url"
              value={instanceURL}
              onChange={(e) => setInstanceURL(e.target.value)}
              className="w-full max-w-lg rounded-lg border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-800 px-3 py-2 text-sm text-gray-900 dark:text-white"
              placeholder="https://infrapilot.example.com"
            />
            {instanceURL && !isLocalHost(instanceURL) && !isHTTPS(instanceURL) && (
              <p className="mt-2 flex items-center gap-2 text-sm text-yellow-600 dark:text-yellow-400">
                <AlertTriangle className="h-4 w-4 shrink-0" />
                The app only connects over HTTPS. Serve this instance over HTTPS and enter its https:// address.
              </p>
            )}
            {isLocalHost(instanceURL) && (
              <p className="mt-2 flex items-center gap-2 text-sm text-yellow-600 dark:text-yellow-400">
                <AlertTriangle className="h-4 w-4 shrink-0" />
                A phone can&apos;t reach localhost. Use this instance&apos;s public https:// address.
              </p>
            )}
          </div>

          {create.error && (
            <div className="p-3 bg-red-500/10 border border-red-500/30 rounded-lg text-red-500 text-sm">
              {(create.error as Error).message}
            </div>
          )}

          {pairedName && (
            <div className="flex items-center gap-2 p-3 bg-green-500/10 border border-green-500/30 rounded-lg text-green-600 dark:text-green-400 text-sm">
              <CheckCircle2 className="h-4 w-4" />
              {pairedName} is connected.
            </div>
          )}

          {pairing && !expired ? (
            <div className="flex flex-col sm:flex-row gap-6 items-start">
              {/* eslint-disable-next-line @next/next/no-img-element */}
              <img
                src={pairing.qr_code}
                alt="Pairing QR code"
                width={220}
                height={220}
                className="rounded-lg bg-white p-2 border border-gray-200"
              />
              <div className="space-y-3 text-sm text-gray-600 dark:text-gray-400">
                <p>
                  Expires in <span className="font-mono text-gray-900 dark:text-white">{mm}:{ss}</span>. Works once.
                </p>
                <p className="flex items-center gap-2">
                  <Loader2 className="h-4 w-4 animate-spin" /> Waiting for your phone...
                </p>
                <button onClick={copyLink} className="flex items-center gap-2 text-primary-600 dark:text-primary-400 hover:underline">
                  <Copy className="h-4 w-4" />
                  {copied ? "Copied" : "Copy pairing link instead"}
                </button>
                <button onClick={() => setPairing(null)} className="block text-gray-500 hover:text-gray-700 dark:hover:text-gray-300">
                  Cancel
                </button>
              </div>
            </div>
          ) : (
            <button
              onClick={() => create.mutate()}
              disabled={create.isPending || !isHTTPS(instanceURL)}
              className="inline-flex items-center gap-2 rounded-lg bg-primary-600 px-4 py-2 text-sm font-medium text-white hover:bg-primary-700 disabled:opacity-50"
            >
              {create.isPending ? <Loader2 className="h-4 w-4 animate-spin" /> : expired ? <RefreshCw className="h-4 w-4" /> : <QrCode className="h-4 w-4" />}
              {expired ? "Code expired, show a new one" : "Show pairing QR code"}
            </button>
          )}
        </div>
      </Card.Body>
    </Card>
  );
}

function DevicesCard() {
  const queryClient = useQueryClient();
  const { data: devices, isLoading } = useQuery({
    queryKey: ["mobileDevices"],
    queryFn: () => api.listMobileDevices(),
  });

  const revoke = useMutation({
    mutationFn: (id: string) => api.deleteAPIKey(id),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["mobileDevices"] }),
  });

  return (
    <Card>
      <Card.Header>
        <div className="flex items-center gap-3">
          <div className="p-2 bg-blue-500/10 rounded-lg">
            <Smartphone className="h-5 w-5 text-blue-500" />
          </div>
          <div>
            <h2 className="text-lg font-semibold text-gray-900 dark:text-white">Your devices</h2>
            <p className="text-sm text-gray-600 dark:text-gray-400">
              Each device signs in with its own key and has the same access you do. Revoke one to sign it out.
            </p>
          </div>
        </div>
      </Card.Header>
      <Card.Body>
        {isLoading ? (
          <Loader2 className="h-5 w-5 animate-spin text-gray-400" />
        ) : !devices?.length ? (
          <p className="text-sm text-gray-500">No devices connected yet.</p>
        ) : (
          <ul className="divide-y divide-gray-200 dark:divide-gray-800">
            {devices.map((d) => (
              <li key={d.id} className="flex items-center justify-between py-3">
                <div>
                  <p className="text-sm font-medium text-gray-900 dark:text-white">{d.name}</p>
                  <p className="text-xs text-gray-500">
                    Connected {formatDistanceToNow(new Date(d.created_at), { addSuffix: true })}
                    {d.last_used_at && ` · last used ${formatDistanceToNow(new Date(d.last_used_at), { addSuffix: true })}`}
                  </p>
                </div>
                <button
                  onClick={() => {
                    if (confirm(`Revoke ${d.name}? The app on that device will be signed out.`)) revoke.mutate(d.id);
                  }}
                  disabled={revoke.isPending}
                  className="inline-flex items-center gap-1 text-sm text-red-500 hover:text-red-600 disabled:opacity-50"
                >
                  <Trash2 className="h-4 w-4" /> Revoke
                </button>
              </li>
            ))}
          </ul>
        )}
      </Card.Body>
    </Card>
  );
}

export default function MobileSettingsPage() {
  return (
    <div className="space-y-6">
      <PairingCard />
      <DevicesCard />
    </div>
  );
}
