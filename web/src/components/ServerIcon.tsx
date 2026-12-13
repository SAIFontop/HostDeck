import type { Server } from '@/api/types';
import { useBlueprintMap } from '@/features/blueprints';
import { GameIcon } from './GameIcon';

export function ServerIcon({ server, size = 40, className }: { server: Pick<Server, 'blueprintId' | 'game'>; size?: number; className?: string }) {
  const map = useBlueprintMap();
  const bp = map.get(server.blueprintId);
  return <GameIcon icon={bp?.icon} image={bp?.image} imageFit={bp?.imageFit} name={server.game} size={size} className={className} />;
}
