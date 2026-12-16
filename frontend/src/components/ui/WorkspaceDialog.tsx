import { X } from "lucide-react";
import { type ReactNode, useEffect, useId, useRef } from "react";

export function WorkspaceDialog({
	title,
	children,
	onDismiss,
}: {
	title: string;
	children: ReactNode;
	onDismiss: () => void;
}) {
	const ref = useRef<HTMLDialogElement>(null);
	const label = useId();
	useEffect(() => {
		const dialog = ref.current;
		dialog?.showModal();
		return () => dialog?.close();
	}, []);
	return (
		<dialog className="modal" aria-labelledby={label} ref={ref} onCancel={onDismiss}>
			<div className="modal-box space-y-4">
				<div className="flex items-center justify-between gap-3">
					<h2 className="text-xl font-semibold" id={label}>
						{title}
					</h2>
					<button
						type="button"
						aria-label="Close"
						className="btn btn-square btn-sm btn-ghost"
						onClick={onDismiss}
					>
						<X size={18} />
					</button>
				</div>
				{children}
			</div>
		</dialog>
	);
}
