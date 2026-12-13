import { PageHeader } from '@/components/ui/Feedback';
import { t } from '@/i18n';
import { UsersPanel } from './UsersPanel';

export default function UsersPage() {
  return (
    <div className="space-y-6">
      <PageHeader title={t('Users')} description={t('People who can sign in to this HostDeck.')} />
      <UsersPanel />
    </div>
  );
}
