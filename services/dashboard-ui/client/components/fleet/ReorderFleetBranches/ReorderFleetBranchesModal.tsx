import {
  DndContext,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import {
  SortableContext,
  arrayMove,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { Icon } from '@/components/common/Icon'
import { Text } from '@/components/common/Text'
import { Modal, type IModal } from '@/components/surfaces/Modal'
import { cn } from '@/utils/classnames'

export type TReorderFleetBranch = {
  id: string
  name: string
}

export interface IReorderFleetBranchesModal extends Omit<IModal, 'onSubmit'> {
  branches: TReorderFleetBranch[]
  isLoading?: boolean
  onOrderChange: (branches: TReorderFleetBranch[]) => void
  onConfirm: () => void
}

const SortableBranchRow = ({ branch }: { branch: TReorderFleetBranch }) => {
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: branch.id })

  return (
    <div
      ref={setNodeRef}
      style={{
        transform: CSS.Translate.toString(transform),
        transition,
        opacity: isDragging ? 0.5 : 1,
      }}
      className={cn(
        'flex items-center gap-2 px-3 py-2.5 rounded-md',
        'bg-cool-grey-50 dark:bg-dark-grey-900',
        'border border-cool-grey-200 dark:border-dark-grey-700'
      )}
    >
      <button
        type="button"
        {...attributes}
        {...listeners}
        aria-label={`Drag ${branch.name}`}
        title="Drag to reorder"
        className={cn(
          'flex items-center justify-center p-1 rounded shrink-0',
          'text-cool-grey-500 hover:text-cool-grey-800 dark:hover:text-cool-grey-300',
          'cursor-grab active:cursor-grabbing'
        )}
      >
        <Icon variant="DotsSixVerticalIcon" size={16} />
      </button>
      <Text variant="body" className="truncate min-w-0">
        {branch.name}
      </Text>
    </div>
  )
}

export const ReorderFleetBranchesModal = ({
  branches,
  isLoading,
  onOrderChange,
  onConfirm,
  ...props
}: IReorderFleetBranchesModal) => {
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } })
  )

  const onDragEnd = (event: DragEndEvent) => {
    const { active, over } = event
    if (!over || active.id === over.id) return
    const from = branches.findIndex((branch) => branch.id === active.id)
    const to = branches.findIndex((branch) => branch.id === over.id)
    if (from < 0 || to < 0) return
    onOrderChange(arrayMove(branches, from, to))
  }

  return (
    <Modal
      size="default"
      heading={
        <Text flex className="gap-3" variant="h3" weight="strong">
          <Icon variant="SortAscendingIcon" size="24" />
          Reorder branches
        </Text>
      }
      primaryActionTrigger={{
        children: 'Save order',
        disabled: isLoading || branches.length < 2,
        onClick: onConfirm,
      }}
      {...props}
    >
      <div className="flex flex-col gap-3">
        <Text variant="body" theme="neutral">
          Drag to set the order shown on the fleet page. New branches appear at
          the bottom until you move them.
        </Text>
        {isLoading ? (
          <div className="flex flex-col gap-2">
            {Array.from({ length: 3 }).map((_, index) => (
              <div
                key={index}
                className="h-11 rounded-md bg-cool-grey-100 dark:bg-dark-grey-800 animate-pulse"
              />
            ))}
          </div>
        ) : branches.length < 2 ? (
          <Text variant="body" theme="neutral">
            You need at least two branches to reorder.
          </Text>
        ) : (
          <DndContext
            sensors={sensors}
            collisionDetection={closestCenter}
            onDragEnd={onDragEnd}
          >
            <SortableContext
              items={branches.map((branch) => branch.id)}
              strategy={verticalListSortingStrategy}
            >
              <div className="flex flex-col gap-2">
                {branches.map((branch) => (
                  <SortableBranchRow key={branch.id} branch={branch} />
                ))}
              </div>
            </SortableContext>
          </DndContext>
        )}
      </div>
    </Modal>
  )
}
