import { useState } from 'react'
import { splitList } from '../utils/ruleScope'

/** Tags as a comma-separated text, which keeps what is typed between them. */
export function TagsField({ tags, onChange }: { tags: string[]; onChange: (tags: string[]) => void }) {
  const [typed, setTyped] = useState('')
  const text = splitList(typed).join() === tags.join() ? typed : tags.join(', ')
  return (
    <div>
      <label htmlFor="soul-tags" className="block text-sm font-medium text-gray-300 mb-2">Tags</label>
      <input
        id="soul-tags"
        type="text"
        value={text}
        onChange={(e) => {
          setTyped(e.target.value)
          onChange(splitList(e.target.value))
        }}
        placeholder="production, shop"
        aria-describedby="soul-tags-hint"
        className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
      />
      <p id="soul-tags-hint" className="mt-2 text-xs text-gray-500">Optional, separated by commas. Alert rules can cover monitors by tag.</p>
    </div>
  )
}
