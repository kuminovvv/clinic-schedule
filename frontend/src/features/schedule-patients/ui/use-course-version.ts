import {useLayoutEffect, useRef, useState} from "react"

// Every committed change invalidates earlier calculations, even after reverting.
export const useCourseVersion = (contentKey: string) => {
  const [snapshot, setSnapshot] = useState({contentKey, version: 0})
  const currentSnapshot = snapshot.contentKey === contentKey
    ? snapshot
    : {contentKey, version: snapshot.version + 1}
  if (snapshot !== currentSnapshot) setSnapshot(currentSnapshot)
  const currentVersion = useRef(currentSnapshot.version)
  useLayoutEffect(() => {
    currentVersion.current = currentSnapshot.version
  }, [currentSnapshot.version])
  return {version: currentSnapshot.version, currentVersion}
}
