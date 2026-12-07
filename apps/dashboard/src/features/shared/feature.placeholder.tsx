import type { LucideIcon } from 'lucide-react'

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'

type FeaturePlaceholderProps = {
  title: string
  description: string
  icon: LucideIcon
}

export function FeaturePlaceholder({
  title,
  description,
  icon: Icon,
}: FeaturePlaceholderProps) {
  return (
    <Card className="flex min-h-[360px] flex-col items-center justify-center text-center">
      <CardHeader className="items-center">
        <div className="mb-2 flex size-12 items-center justify-center rounded-xl bg-muted">
          <Icon className="size-6 text-muted-foreground" />
        </div>

        <CardTitle>{title}</CardTitle>
        <CardDescription className="max-w-md">
          {description}
        </CardDescription>
      </CardHeader>

      <CardContent>
        <Badge variant="outline">
          Em desenvolvimento
        </Badge>
      </CardContent>
    </Card>
  )
}